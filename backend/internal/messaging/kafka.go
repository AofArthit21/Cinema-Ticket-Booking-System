package messaging

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"cinema-booking/backend/internal/model"
	"github.com/segmentio/kafka-go"
)

type AuditWriter interface {
	AddAudit(context.Context, model.AuditLog) error
}

type Kafka struct {
	brokers []string
	topic   string
	writer  *kafka.Writer
	reader  *kafka.Reader
	store   AuditWriter
}

func New(brokers []string, topic string, store AuditWriter) *Kafka {
	return &Kafka{
		brokers: brokers,
		topic:   topic,
		writer:  &kafka.Writer{Addr: kafka.TCP(brokers...), Topic: topic, Balancer: &kafka.LeastBytes{}, RequiredAcks: kafka.RequireAll, Async: false},
		reader:  kafka.NewReader(kafka.ReaderConfig{Brokers: brokers, Topic: topic, GroupID: "cinema-audit-consumer", MinBytes: 1, MaxBytes: 10e6, MaxWait: time.Second, WatchPartitionChanges: true, PartitionWatchInterval: 2 * time.Second}),
		store:   store,
	}
}

// EnsureTopic runs before the group consumer joins. Without this, a brand-new
// cluster can assign zero partitions while Kafka is still auto-creating the topic.
func (k *Kafka) EnsureTopic(ctx context.Context) error {
	for {
		conn, err := kafka.DialLeader(ctx, "tcp", k.brokers[0], k.topic, 0)
		if err == nil {
			return conn.Close()
		}
		log.Printf("waiting for Kafka topic %s: %v", k.topic, err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func (k *Kafka) PublishBooking(ctx context.Context, event model.BookingEvent) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}
	return k.writer.WriteMessages(ctx, kafka.Message{Key: []byte(event.Booking.ID), Value: payload, Time: event.CreatedAt})
}

func (k *Kafka) Consume(ctx context.Context) {
	for {
		message, err := k.reader.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("kafka consume: %v", err)
			time.Sleep(2 * time.Second)
			continue
		}
		var event model.BookingEvent
		if err := json.Unmarshal(message.Value, &event); err != nil {
			log.Printf("kafka invalid event: %v", err)
			_ = k.reader.CommitMessages(ctx, message)
			continue
		}
		entry := model.AuditLog{
			ID:   "booking-success:" + event.Booking.ID,
			Type: "BOOKING_SUCCESS", UserID: event.Booking.UserID, ShowtimeID: event.Booking.ShowtimeID,
			SeatID: event.Booking.SeatID, Message: "Booking succeeded; mock notification sent",
			Metadata: map[string]any{"bookingId": event.Booking.ID, "notification": "mock-email"}, CreatedAt: time.Now().UTC(),
		}
		if err := k.store.AddAudit(ctx, entry); err != nil {
			log.Printf("kafka audit handler: %v", err)
			continue // Do not commit: Kafka will redeliver.
		}
		if err := k.reader.CommitMessages(ctx, message); err != nil {
			log.Printf("kafka commit: %v", err)
		}
	}
}

func (k *Kafka) Close() {
	_ = k.writer.Close()
	_ = k.reader.Close()
}
