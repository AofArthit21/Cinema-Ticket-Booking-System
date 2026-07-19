package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"cinema-booking/backend/internal/model"
	"cinema-booking/backend/internal/realtime"
	"cinema-booking/backend/internal/store"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

var (
	ErrSeatUnavailable = errors.New("seat is unavailable")
	ErrHoldNotOwned    = errors.New("hold is missing, expired, or belongs to another user")
	ErrSeatNotFound    = errors.New("seat not found")
)

type Repository interface {
	GetShowtime(context.Context, string) (model.Showtime, error)
	IsBooked(context.Context, string, string) (bool, error)
	BookedSeatIDs(context.Context, string) (map[string]bool, error)
	CreateBooking(context.Context, model.Booking) (model.Booking, error)
	AddAudit(context.Context, model.AuditLog) error
}

type Publisher interface {
	PublishBooking(context.Context, model.BookingEvent) error
}

type BookingService struct {
	repo      Repository
	redis     *redis.Client
	hub       *realtime.Hub
	publisher Publisher
	lockTTL   time.Duration
}

func NewBookingService(repo Repository, redisClient *redis.Client, hub *realtime.Hub, publisher Publisher, lockTTL time.Duration) *BookingService {
	return &BookingService{repo: repo, redis: redisClient, hub: hub, publisher: publisher, lockTTL: lockTTL}
}

func (s *BookingService) Seats(ctx context.Context, userID, showtimeID string) (model.Showtime, []model.SeatView, error) {
	showtime, err := s.repo.GetShowtime(ctx, showtimeID)
	if err != nil {
		return model.Showtime{}, nil, err
	}
	booked, err := s.repo.BookedSeatIDs(ctx, showtimeID)
	if err != nil {
		return model.Showtime{}, nil, err
	}
	pipe := s.redis.Pipeline()
	gets := make(map[string]*redis.StringCmd, len(showtime.Seats))
	ttls := make(map[string]*redis.DurationCmd, len(showtime.Seats))
	for _, seat := range showtime.Seats {
		key := lockKey(showtimeID, seat.ID)
		gets[seat.ID] = pipe.Get(ctx, key)
		ttls[seat.ID] = pipe.PTTL(ctx, key)
	}
	_, _ = pipe.Exec(ctx)
	views := make([]model.SeatView, 0, len(showtime.Seats))
	for _, seat := range showtime.Seats {
		view := model.SeatView{Seat: seat, Status: "AVAILABLE"}
		if booked[seat.ID] {
			view.Status = "BOOKED"
		} else if raw, err := gets[seat.ID].Result(); err == nil {
			var hold model.Hold
			if json.Unmarshal([]byte(raw), &hold) == nil {
				view.Status = "LOCKED"
				view.LockedByMe = hold.UserID == userID
				ttl := ttls[seat.ID].Val()
				if ttl > 0 {
					expires := time.Now().UTC().Add(ttl)
					view.ExpiresAt = &expires
				}
			}
		}
		views = append(views, view)
	}
	return showtime, views, nil
}

func (s *BookingService) Acquire(ctx context.Context, userID, showtimeID, seatID string) (model.Hold, error) {
	showtime, err := s.repo.GetShowtime(ctx, showtimeID)
	if err != nil {
		return model.Hold{}, err
	}
	if !containsSeat(showtime.Seats, seatID) {
		return model.Hold{}, ErrSeatNotFound
	}
	booked, err := s.repo.IsBooked(ctx, showtimeID, seatID)
	if err != nil {
		return model.Hold{}, err
	}
	if booked {
		return model.Hold{}, ErrSeatUnavailable
	}
	hold := model.Hold{ID: uuid.NewString(), UserID: userID, ShowtimeID: showtimeID, SeatID: seatID, ExpiresAt: time.Now().UTC().Add(s.lockTTL)}
	raw, _ := json.Marshal(hold)
	ok, err := s.redis.SetNX(ctx, lockKey(showtimeID, seatID), raw, s.lockTTL).Result()
	if err != nil {
		s.auditError(ctx, userID, showtimeID, seatID, "Redis lock failed", err)
		return model.Hold{}, err
	}
	if !ok {
		return model.Hold{}, ErrSeatUnavailable
	}
	// Re-check the durable store after lock acquisition to close a lock-expiry/booking race.
	booked, err = s.repo.IsBooked(ctx, showtimeID, seatID)
	if err != nil || booked {
		_, _ = compareDelete.Run(ctx, s.redis, []string{lockKey(showtimeID, seatID)}, string(raw)).Result()
		if err != nil {
			return model.Hold{}, err
		}
		return model.Hold{}, ErrSeatUnavailable
	}
	expires := hold.ExpiresAt
	s.hub.Broadcast(model.SeatEvent{Type: "SEAT_STATUS_CHANGED", ShowtimeID: showtimeID, SeatID: seatID, Status: "LOCKED", ExpiresAt: &expires})
	return hold, nil
}

func (s *BookingService) Release(ctx context.Context, userID, showtimeID, seatID, holdID, reason string) error {
	hold, raw, err := s.ownedHold(ctx, userID, showtimeID, seatID, holdID)
	if err != nil {
		return err
	}
	deleted, err := compareDelete.Run(ctx, s.redis, []string{lockKey(showtimeID, seatID)}, raw).Int()
	if err != nil {
		return err
	}
	if deleted == 0 {
		return ErrHoldNotOwned
	}
	s.hub.Broadcast(model.SeatEvent{Type: "SEAT_STATUS_CHANGED", ShowtimeID: showtimeID, SeatID: seatID, Status: "AVAILABLE"})
	_ = s.repo.AddAudit(ctx, model.AuditLog{Type: "SEAT_RELEASED", UserID: hold.UserID, ShowtimeID: showtimeID, SeatID: seatID, Message: reason})
	return nil
}

func (s *BookingService) Confirm(ctx context.Context, user model.User, showtimeID, seatID, holdID string) (model.Booking, error) {
	_, raw, err := s.ownedHold(ctx, user.ID, showtimeID, seatID, holdID)
	if err != nil {
		return model.Booking{}, err
	}
	// Atomically prove ownership again and keep a near-expiry lease alive while MongoDB commits.
	// This never shortens the user's original TTL.
	extended, err := compareExtend.Run(ctx, s.redis, []string{lockKey(showtimeID, seatID)}, raw, 30000).Int()
	if err != nil || extended == 0 {
		return model.Booking{}, ErrHoldNotOwned
	}
	showtime, err := s.repo.GetShowtime(ctx, showtimeID)
	if err != nil {
		return model.Booking{}, err
	}
	booking := model.Booking{
		ID: uuid.NewString(), UserID: user.ID, UserEmail: user.Email, ShowtimeID: showtimeID, Movie: showtime.Movie,
		SeatID: seatID, Amount: showtime.Price, Status: "BOOKED", PaymentRef: "mock_" + uuid.NewString(), BookedAt: time.Now().UTC(),
	}
	booking, err = s.repo.CreateBooking(ctx, booking)
	if err != nil {
		if errors.Is(err, store.ErrDuplicateBooking) {
			return model.Booking{}, ErrSeatUnavailable
		}
		return model.Booking{}, err
	}
	_, _ = compareDelete.Run(ctx, s.redis, []string{lockKey(showtimeID, seatID)}, raw).Result()
	s.hub.Broadcast(model.SeatEvent{Type: "SEAT_STATUS_CHANGED", ShowtimeID: showtimeID, SeatID: seatID, Status: "BOOKED"})
	if err := s.publisher.PublishBooking(ctx, model.BookingEvent{Type: "booking.succeeded", Booking: booking, CreatedAt: time.Now().UTC()}); err != nil {
		s.auditError(ctx, user.ID, showtimeID, seatID, "Booking saved but Kafka publish failed", err)
	}
	return booking, nil
}

func (s *BookingService) WatchExpirations(ctx context.Context) {
	_ = s.redis.ConfigSet(ctx, "notify-keyspace-events", "Ex").Err()
	pubsub := s.redis.PSubscribe(ctx, "__keyevent@0__:expired")
	defer pubsub.Close()
	for message := range pubsub.Channel() {
		showtimeID, seatID, ok := parseLockKey(message.Payload)
		if !ok {
			continue
		}
		s.hub.Broadcast(model.SeatEvent{Type: "SEAT_STATUS_CHANGED", ShowtimeID: showtimeID, SeatID: seatID, Status: "AVAILABLE"})
		_ = s.repo.AddAudit(ctx, model.AuditLog{Type: "BOOKING_TIMEOUT", ShowtimeID: showtimeID, SeatID: seatID, Message: "Seat hold expired after lock TTL"})
		_ = s.repo.AddAudit(ctx, model.AuditLog{Type: "SEAT_RELEASED", ShowtimeID: showtimeID, SeatID: seatID, Message: "Seat released automatically after timeout"})
	}
}

func (s *BookingService) ownedHold(ctx context.Context, userID, showtimeID, seatID, holdID string) (model.Hold, string, error) {
	raw, err := s.redis.Get(ctx, lockKey(showtimeID, seatID)).Result()
	if err != nil {
		return model.Hold{}, "", ErrHoldNotOwned
	}
	var hold model.Hold
	if json.Unmarshal([]byte(raw), &hold) != nil || hold.UserID != userID || hold.ID != holdID {
		return model.Hold{}, "", ErrHoldNotOwned
	}
	return hold, raw, nil
}

func (s *BookingService) auditError(ctx context.Context, userID, showtimeID, seatID, message string, err error) {
	_ = s.repo.AddAudit(ctx, model.AuditLog{Type: "SYSTEM_ERROR", UserID: userID, ShowtimeID: showtimeID, SeatID: seatID, Message: message, Metadata: map[string]any{"error": err.Error()}})
}

var compareDelete = redis.NewScript(`if redis.call("GET", KEYS[1]) == ARGV[1] then return redis.call("DEL", KEYS[1]) else return 0 end`)
var compareExtend = redis.NewScript(`
if redis.call("GET", KEYS[1]) ~= ARGV[1] then return 0 end
local ttl = redis.call("PTTL", KEYS[1])
if ttl < tonumber(ARGV[2]) then redis.call("PEXPIRE", KEYS[1], ARGV[2]) end
return 1`)

func lockKey(showtimeID, seatID string) string {
	return fmt.Sprintf("cinema:lock:%s:%s", showtimeID, seatID)
}

func parseLockKey(key string) (string, string, bool) {
	parts := strings.Split(key, ":")
	if len(parts) != 4 || parts[0] != "cinema" || parts[1] != "lock" {
		return "", "", false
	}
	return parts[2], parts[3], true
}

func containsSeat(seats []model.Seat, id string) bool {
	for _, seat := range seats {
		if seat.ID == id {
			return true
		}
	}
	return false
}
