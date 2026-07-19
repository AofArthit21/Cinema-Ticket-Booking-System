package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"cinema-booking/backend/internal/api"
	"cinema-booking/backend/internal/auth"
	"cinema-booking/backend/internal/config"
	"cinema-booking/backend/internal/messaging"
	"cinema-booking/backend/internal/realtime"
	"cinema-booking/backend/internal/service"
	"cinema-booking/backend/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

func main() {
	cfg := config.Load()
	rootCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	mongoStore := waitForMongo(rootCtx, cfg)
	defer mongoStore.Close(context.Background())
	if err := mongoStore.Prepare(rootCtx); err != nil {
		log.Fatalf("prepare MongoDB: %v", err)
	}
	redisClient := redis.NewClient(&redis.Options{Addr: cfg.RedisAddress, Password: cfg.RedisPassword})
	waitForRedis(rootCtx, redisClient)
	defer redisClient.Close()

	hub := realtime.NewHub(cfg.FrontendURL)
	kafkaClient := messaging.New(cfg.KafkaBrokers, cfg.KafkaTopic, mongoStore)
	defer kafkaClient.Close()
	if err := kafkaClient.EnsureTopic(rootCtx); err != nil {
		log.Fatalf("prepare Kafka topic: %v", err)
	}
	bookingService := service.NewBookingService(mongoStore, redisClient, hub, kafkaClient, cfg.LockTTL)
	authManager := auth.New(cfg, mongoStore)
	handler := api.New(mongoStore, bookingService, hub)

	go kafkaClient.Consume(rootCtx)
	go bookingService.WatchExpirations(rootCtx)

	router := gin.New()
	router.Use(gin.Logger(), gin.Recovery(), cors(cfg.FrontendURL))
	router.GET("/health", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) })
	authRoutes := router.Group("/api/auth")
	authRoutes.GET("/google", authManager.GoogleLogin)
	authRoutes.GET("/google/callback", authManager.GoogleCallback)
	authRoutes.POST("/dev-login", authManager.DevLogin)
	authRoutes.POST("/logout", authManager.Logout)
	authRoutes.GET("/me", authManager.Middleware(), func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"user": auth.CurrentUser(c)}) })

	protected := router.Group("/api", authManager.Middleware())
	protected.GET("/showtimes", handler.Showtimes)
	protected.GET("/showtimes/:showtimeID/seats", handler.Seats)
	protected.POST("/showtimes/:showtimeID/seats/:seatID/lock", handler.LockSeat)
	protected.DELETE("/showtimes/:showtimeID/seats/:seatID/lock", handler.ReleaseSeat)
	protected.POST("/bookings/confirm", handler.Confirm)
	protected.GET("/bookings/mine", handler.MyBookings)
	protected.GET("/ws/showtimes/:showtimeID", handler.WebSocket)
	admin := protected.Group("/admin", auth.RequireAdmin())
	admin.GET("/bookings", handler.AdminBookings)
	admin.GET("/audit-logs", handler.AdminAudit)

	server := &http.Server{Addr: ":" + cfg.Port, Handler: router, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		log.Printf("backend listening on :%s", cfg.Port)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("HTTP server: %v", err)
		}
	}()
	<-rootCtx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = server.Shutdown(shutdownCtx)
}

func waitForMongo(ctx context.Context, cfg config.Config) *store.MongoStore {
	for {
		attemptCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		result, err := store.Connect(attemptCtx, cfg.MongoURI, cfg.MongoDatabase)
		cancel()
		if err == nil {
			return result
		}
		log.Printf("waiting for MongoDB: %v", err)
		select {
		case <-ctx.Done():
			log.Fatal("stopped while waiting for MongoDB")
		case <-time.After(2 * time.Second):
		}
	}
}

func waitForRedis(ctx context.Context, client *redis.Client) {
	for {
		attemptCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		err := client.Ping(attemptCtx).Err()
		cancel()
		if err == nil {
			return
		}
		log.Printf("waiting for Redis: %v", err)
		select {
		case <-ctx.Done():
			log.Fatal("stopped while waiting for Redis")
		case <-time.After(2 * time.Second):
		}
	}
}

func cors(frontendURL string) gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin == frontendURL {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Access-Control-Allow-Credentials", "true")
			c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization")
			c.Header("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}
