package model

import "time"

const (
	RoleUser  = "USER"
	RoleAdmin = "ADMIN"
)

type User struct {
	ID        string    `bson:"_id" json:"id"`
	Email     string    `bson:"email" json:"email"`
	Name      string    `bson:"name" json:"name"`
	Picture   string    `bson:"picture,omitempty" json:"picture,omitempty"`
	Role      string    `bson:"role" json:"role"`
	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
}

type Seat struct {
	ID     string `bson:"id" json:"id"`
	Row    string `bson:"row" json:"row"`
	Number int    `bson:"number" json:"number"`
}

type Showtime struct {
	ID        string    `bson:"_id" json:"id"`
	Movie     string    `bson:"movie" json:"movie"`
	Theater   string    `bson:"theater" json:"theater"`
	StartsAt  time.Time `bson:"starts_at" json:"startsAt"`
	Price     float64   `bson:"price" json:"price"`
	Seats     []Seat    `bson:"seats" json:"-"`
	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
}

type SeatView struct {
	Seat
	Status     string     `json:"status"`
	LockedByMe bool       `json:"lockedByMe,omitempty"`
	ExpiresAt  *time.Time `json:"expiresAt,omitempty"`
}

type Booking struct {
	ID         string    `bson:"_id" json:"id"`
	UserID     string    `bson:"user_id" json:"userId"`
	UserEmail  string    `bson:"user_email" json:"userEmail"`
	ShowtimeID string    `bson:"showtime_id" json:"showtimeId"`
	Movie      string    `bson:"movie" json:"movie"`
	SeatID     string    `bson:"seat_id" json:"seatId"`
	Amount     float64   `bson:"amount" json:"amount"`
	Status     string    `bson:"status" json:"status"`
	PaymentRef string    `bson:"payment_ref" json:"paymentRef"`
	BookedAt   time.Time `bson:"booked_at" json:"bookedAt"`
}

type AuditLog struct {
	ID         string         `bson:"_id" json:"id"`
	Type       string         `bson:"type" json:"type"`
	UserID     string         `bson:"user_id,omitempty" json:"userId,omitempty"`
	ShowtimeID string         `bson:"showtime_id,omitempty" json:"showtimeId,omitempty"`
	SeatID     string         `bson:"seat_id,omitempty" json:"seatId,omitempty"`
	Message    string         `bson:"message" json:"message"`
	Metadata   map[string]any `bson:"metadata,omitempty" json:"metadata,omitempty"`
	CreatedAt  time.Time      `bson:"created_at" json:"createdAt"`
}

type SeatEvent struct {
	Type       string     `json:"type"`
	ShowtimeID string     `json:"showtimeId"`
	SeatID     string     `json:"seatId"`
	Status     string     `json:"status"`
	ExpiresAt  *time.Time `json:"expiresAt,omitempty"`
}

type Hold struct {
	ID         string    `json:"id"`
	UserID     string    `json:"userId"`
	ShowtimeID string    `json:"showtimeId"`
	SeatID     string    `json:"seatId"`
	ExpiresAt  time.Time `json:"expiresAt"`
}

type BookingEvent struct {
	Type      string    `json:"type"`
	Booking   Booking   `json:"booking"`
	CreatedAt time.Time `json:"createdAt"`
}
