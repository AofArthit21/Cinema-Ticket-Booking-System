package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"cinema-booking/backend/internal/model"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

var ErrDuplicateBooking = errors.New("seat is already booked")

type MongoStore struct {
	client    *mongo.Client
	database  *mongo.Database
	users     *mongo.Collection
	showtimes *mongo.Collection
	bookings  *mongo.Collection
	auditLogs *mongo.Collection
}

func Connect(ctx context.Context, uri, database string) (*MongoStore, error) {
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		return nil, err
	}
	if err := client.Ping(ctx, nil); err != nil {
		_ = client.Disconnect(ctx)
		return nil, err
	}
	db := client.Database(database)
	return &MongoStore{
		client: client, database: db,
		users: db.Collection("users"), showtimes: db.Collection("showtimes"),
		bookings: db.Collection("bookings"), auditLogs: db.Collection("audit_logs"),
	}, nil
}

func (s *MongoStore) Close(ctx context.Context) error { return s.client.Disconnect(ctx) }

func (s *MongoStore) Prepare(ctx context.Context) error {
	_, err := s.bookings.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "showtime_id", Value: 1}, {Key: "seat_id", Value: 1}},
		Options: options.Index().SetUnique(true).SetName("unique_booked_seat"),
	})
	if err != nil {
		return fmt.Errorf("create booking index: %w", err)
	}
	_, _ = s.auditLogs.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "created_at", Value: -1}}})
	_, _ = s.bookings.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "user_id", Value: 1}}})
	return s.seed(ctx)
}

func (s *MongoStore) seed(ctx context.Context) error {
	count, err := s.showtimes.CountDocuments(ctx, bson.M{})
	if err != nil || count > 0 {
		return err
	}
	seats := make([]model.Seat, 0, 40)
	for _, row := range []string{"A", "B", "C", "D", "E"} {
		for number := 1; number <= 8; number++ {
			seats = append(seats, model.Seat{ID: fmt.Sprintf("%s%d", row, number), Row: row, Number: number})
		}
	}
	now := time.Now().UTC()
	_, err = s.showtimes.InsertMany(ctx, []any{
		model.Showtime{ID: "show-1", Movie: "The Distributed Adventure", Theater: "Theater 1", StartsAt: now.Add(2 * time.Hour).Truncate(time.Minute), Price: 240, Seats: seats, CreatedAt: now},
		model.Showtime{ID: "show-2", Movie: "Concurrency Wars", Theater: "Theater 2", StartsAt: now.Add(26 * time.Hour).Truncate(time.Minute), Price: 280, Seats: seats, CreatedAt: now},
	})
	return err
}

func (s *MongoStore) UpsertUser(ctx context.Context, user model.User) error {
	now := time.Now().UTC()
	user.UpdatedAt = now
	_, err := s.users.UpdateOne(ctx, bson.M{"_id": user.ID}, bson.M{
		"$set":         bson.M{"email": user.Email, "name": user.Name, "picture": user.Picture, "role": user.Role, "updated_at": now},
		"$setOnInsert": bson.M{"created_at": now},
	}, options.Update().SetUpsert(true))
	return err
}

func (s *MongoStore) ListShowtimes(ctx context.Context) ([]model.Showtime, error) {
	cursor, err := s.showtimes.Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "starts_at", Value: 1}}))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	var result []model.Showtime
	err = cursor.All(ctx, &result)
	return result, err
}

func (s *MongoStore) GetShowtime(ctx context.Context, id string) (model.Showtime, error) {
	var result model.Showtime
	err := s.showtimes.FindOne(ctx, bson.M{"_id": id}).Decode(&result)
	return result, err
}

func (s *MongoStore) IsBooked(ctx context.Context, showtimeID, seatID string) (bool, error) {
	count, err := s.bookings.CountDocuments(ctx, bson.M{"showtime_id": showtimeID, "seat_id": seatID}, options.Count().SetLimit(1))
	return count > 0, err
}

func (s *MongoStore) BookedSeatIDs(ctx context.Context, showtimeID string) (map[string]bool, error) {
	cursor, err := s.bookings.Find(ctx, bson.M{"showtime_id": showtimeID}, options.Find().SetProjection(bson.M{"seat_id": 1}))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	booked := map[string]bool{}
	for cursor.Next(ctx) {
		var row struct {
			SeatID string `bson:"seat_id"`
		}
		if err := cursor.Decode(&row); err != nil {
			return nil, err
		}
		booked[row.SeatID] = true
	}
	return booked, cursor.Err()
}

func (s *MongoStore) CreateBooking(ctx context.Context, booking model.Booking) (model.Booking, error) {
	_, err := s.bookings.InsertOne(ctx, booking)
	if mongo.IsDuplicateKeyError(err) {
		return model.Booking{}, ErrDuplicateBooking
	}
	return booking, err
}

func (s *MongoStore) ListBookings(ctx context.Context, userID, showtimeID string) ([]model.Booking, error) {
	filter := bson.M{}
	if userID != "" {
		filter["user_id"] = userID
	}
	if showtimeID != "" {
		filter["showtime_id"] = showtimeID
	}
	cursor, err := s.bookings.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "booked_at", Value: -1}}).SetLimit(200))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	var result []model.Booking
	err = cursor.All(ctx, &result)
	return result, err
}

func (s *MongoStore) AddAudit(ctx context.Context, entry model.AuditLog) error {
	if entry.ID == "" {
		entry.ID = uuid.NewString()
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	_, err := s.auditLogs.InsertOne(ctx, entry)
	if mongo.IsDuplicateKeyError(err) {
		return nil // Deterministic Kafka event IDs make the consumer idempotent.
	}
	return err
}

func (s *MongoStore) ListAudit(ctx context.Context, eventType string) ([]model.AuditLog, error) {
	filter := bson.M{}
	if eventType != "" {
		filter["type"] = eventType
	}
	cursor, err := s.auditLogs.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}).SetLimit(200))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	var result []model.AuditLog
	err = cursor.All(ctx, &result)
	return result, err
}
