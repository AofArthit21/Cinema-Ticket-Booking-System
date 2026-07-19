package api

import (
	"errors"
	"net/http"

	"cinema-booking/backend/internal/auth"
	"cinema-booking/backend/internal/realtime"
	"cinema-booking/backend/internal/service"
	"cinema-booking/backend/internal/store"
	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/mongo"
)

type Handler struct {
	store   *store.MongoStore
	booking *service.BookingService
	hub     *realtime.Hub
}

func New(store *store.MongoStore, booking *service.BookingService, hub *realtime.Hub) *Handler {
	return &Handler{store: store, booking: booking, hub: hub}
}

func (h *Handler) Showtimes(c *gin.Context) {
	items, err := h.store.ListShowtimes(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"showtimes": items})
}

func (h *Handler) Seats(c *gin.Context) {
	showtime, seats, err := h.booking.Seats(c.Request.Context(), auth.CurrentUser(c).ID, c.Param("showtimeID"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"showtime": showtime, "seats": seats})
}

func (h *Handler) LockSeat(c *gin.Context) {
	hold, err := h.booking.Acquire(c.Request.Context(), auth.CurrentUser(c).ID, c.Param("showtimeID"), c.Param("seatID"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"hold": hold})
}

func (h *Handler) ReleaseSeat(c *gin.Context) {
	holdID := c.Query("hold_id")
	if holdID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "hold_id is required"})
		return
	}
	err := h.booking.Release(c.Request.Context(), auth.CurrentUser(c).ID, c.Param("showtimeID"), c.Param("seatID"), holdID, "Seat released by user")
	if err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) Confirm(c *gin.Context) {
	var input struct {
		ShowtimeID string `json:"showtimeId" binding:"required"`
		SeatID     string `json:"seatId" binding:"required"`
		HoldID     string `json:"holdId" binding:"required"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "showtimeId, seatId and holdId are required"})
		return
	}
	booking, err := h.booking.Confirm(c.Request.Context(), auth.CurrentUser(c), input.ShowtimeID, input.SeatID, input.HoldID)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"booking": booking})
}

func (h *Handler) MyBookings(c *gin.Context) {
	items, err := h.store.ListBookings(c.Request.Context(), auth.CurrentUser(c).ID, "")
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"bookings": items})
}

func (h *Handler) AdminBookings(c *gin.Context) {
	items, err := h.store.ListBookings(c.Request.Context(), c.Query("user_id"), c.Query("showtime_id"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"bookings": items})
}

func (h *Handler) AdminAudit(c *gin.Context) {
	items, err := h.store.ListAudit(c.Request.Context(), c.Query("type"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"auditLogs": items})
}

func (h *Handler) WebSocket(c *gin.Context) {
	if err := h.hub.Serve(c.Writer, c.Request, c.Param("showtimeID")); err != nil {
		return
	}
}

func fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrSeatUnavailable), errors.Is(err, service.ErrHoldNotOwned):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	case errors.Is(err, service.ErrSeatNotFound), errors.Is(err, mongo.ErrNoDocuments):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
	}
}
