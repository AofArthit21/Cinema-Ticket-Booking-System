package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Port               string
	MongoURI           string
	MongoDatabase      string
	RedisAddress       string
	RedisPassword      string
	KafkaBrokers       []string
	KafkaTopic         string
	JWTSecret          string
	FrontendURL        string
	GoogleClientID     string
	GoogleClientSecret string
	GoogleRedirectURL  string
	AdminEmails        map[string]bool
	DevAuthEnabled     bool
	CookieSecure       bool
	LockTTL            time.Duration
}

func Load() Config {
	return Config{
		Port:               env("PORT", "8080"),
		MongoURI:           env("MONGO_URI", "mongodb://localhost:27017"),
		MongoDatabase:      env("MONGO_DATABASE", "cinema"),
		RedisAddress:       env("REDIS_ADDRESS", "localhost:6379"),
		RedisPassword:      os.Getenv("REDIS_PASSWORD"),
		KafkaBrokers:       split(env("KAFKA_BROKERS", "localhost:9092")),
		KafkaTopic:         env("KAFKA_TOPIC", "booking.events"),
		JWTSecret:          env("JWT_SECRET", "change-me-in-production"),
		FrontendURL:        env("FRONTEND_URL", "http://localhost:3000"),
		GoogleClientID:     os.Getenv("GOOGLE_CLIENT_ID"),
		GoogleClientSecret: os.Getenv("GOOGLE_CLIENT_SECRET"),
		GoogleRedirectURL:  env("GOOGLE_REDIRECT_URL", "http://localhost:3000/api/auth/google/callback"),
		AdminEmails:        set(split(os.Getenv("ADMIN_EMAILS"))),
		DevAuthEnabled:     boolean("DEV_AUTH_ENABLED", false),
		CookieSecure:       boolean("COOKIE_SECURE", false),
		LockTTL:            durationSeconds("LOCK_TTL_SECONDS", 300),
	}
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func split(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if item := strings.TrimSpace(part); item != "" {
			result = append(result, item)
		}
	}
	return result
}

func set(values []string) map[string]bool {
	result := make(map[string]bool, len(values))
	for _, value := range values {
		result[strings.ToLower(value)] = true
	}
	return result
}

func boolean(key string, fallback bool) bool {
	value, err := strconv.ParseBool(os.Getenv(key))
	if err != nil {
		return fallback
	}
	return value
}

func durationSeconds(key string, fallback int) time.Duration {
	value, err := strconv.Atoi(os.Getenv(key))
	if err != nil || value <= 0 {
		value = fallback
	}
	return time.Duration(value) * time.Second
}
