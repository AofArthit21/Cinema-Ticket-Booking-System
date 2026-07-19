package service

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"cinema-booking/backend/internal/model"
	"cinema-booking/backend/internal/realtime"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

type fakeRepository struct{}

func (fakeRepository) GetShowtime(context.Context, string) (model.Showtime, error) {
	return model.Showtime{ID: "show-1", Seats: []model.Seat{{ID: "A1", Row: "A", Number: 1}}}, nil
}
func (fakeRepository) IsBooked(context.Context, string, string) (bool, error) { return false, nil }
func (fakeRepository) BookedSeatIDs(context.Context, string) (map[string]bool, error) {
	return map[string]bool{}, nil
}
func (fakeRepository) CreateBooking(context.Context, model.Booking) (model.Booking, error) {
	panic("not used")
}
func (fakeRepository) AddAudit(context.Context, model.AuditLog) error { return nil }

type fakePublisher struct{}

func (fakePublisher) PublishBooking(context.Context, model.BookingEvent) error { return nil }

func TestAcquireAllowsOnlyOneConcurrentWinner(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	service := NewBookingService(fakeRepository{}, client, realtime.NewHub(), fakePublisher{}, 5*time.Minute)

	const contenders = 30
	start := make(chan struct{})
	var winners atomic.Int32
	var group sync.WaitGroup
	group.Add(contenders)
	for i := 0; i < contenders; i++ {
		go func(index int) {
			defer group.Done()
			<-start
			if _, err := service.Acquire(context.Background(), string(rune('a'+index)), "show-1", "A1"); err == nil {
				winners.Add(1)
			}
		}(i)
	}
	close(start)
	group.Wait()
	if got := winners.Load(); got != 1 {
		t.Fatalf("expected exactly one lock winner, got %d", got)
	}
}
