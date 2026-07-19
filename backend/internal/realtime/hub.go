package realtime

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sync"
	"time"

	"cinema-booking/backend/internal/model"
	"github.com/gorilla/websocket"
)

type client struct {
	conn       *websocket.Conn
	showtimeID string
	send       chan []byte
}

type Hub struct {
	mu            sync.RWMutex
	clients       map[string]map[*client]struct{}
	allowedOrigin string
}

func NewHub(allowedOrigin ...string) *Hub {
	origin := ""
	if len(allowedOrigin) > 0 {
		origin = allowedOrigin[0]
	}
	return &Hub{clients: make(map[string]map[*client]struct{}), allowedOrigin: origin}
}

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true }, // Authentication is still required; proxy is same-origin in production.
}

func (h *Hub) Serve(w http.ResponseWriter, r *http.Request, showtimeID string) error {
	if origin := r.Header.Get("Origin"); origin != "" && h.allowedOrigin != "" && origin != h.allowedOrigin {
		http.Error(w, "websocket origin not allowed", http.StatusForbidden)
		return errors.New("websocket origin not allowed")
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return err
	}
	c := &client{conn: conn, showtimeID: showtimeID, send: make(chan []byte, 16)}
	h.add(c)
	go h.writePump(c)
	h.readPump(c)
	return nil
}

func (h *Hub) Broadcast(event model.SeatEvent) {
	payload, err := json.Marshal(event)
	if err != nil {
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients[event.ShowtimeID] {
		select {
		case c.send <- payload:
		default:
			go h.remove(c)
		}
	}
}

func (h *Hub) add(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.clients[c.showtimeID] == nil {
		h.clients[c.showtimeID] = make(map[*client]struct{})
	}
	h.clients[c.showtimeID][c] = struct{}{}
}

func (h *Hub) remove(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if clients := h.clients[c.showtimeID]; clients != nil {
		if _, ok := clients[c]; ok {
			delete(clients, c)
			close(c.send)
			_ = c.conn.Close()
		}
		if len(clients) == 0 {
			delete(h.clients, c.showtimeID)
		}
	}
}

func (h *Hub) readPump(c *client) {
	defer h.remove(c)
	_ = c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	})
	for {
		if _, _, err := c.conn.ReadMessage(); err != nil {
			return
		}
	}
}

func (h *Hub) writePump(c *client) {
	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case payload, ok := <-c.send:
			if !ok {
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, payload); err != nil {
				return
			}
		case <-ticker.C:
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				log.Printf("websocket ping: %v", err)
				return
			}
		}
	}
}
