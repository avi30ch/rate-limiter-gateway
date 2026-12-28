package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	Addr            string
	RedisAddr       string
	RedisPassword   string
	RedisDB         int
	LogLevel        string
	ShutdownTimeout time.Duration
	UpstreamTimeout time.Duration
	CacheTTL        time.Duration
	PolicyChannel   string
}

func Load() (Config, error) {
	cfg := Config{
		Addr:            getenv("GATEWAY_ADDR", ":8080"),
		RedisAddr:       getenv("REDIS_ADDR", "localhost:6379"),
		RedisPassword:   os.Getenv("REDIS_PASSWORD"),
		LogLevel:        getenv("LOG_LEVEL", "info"),
		ShutdownTimeout: durationEnv("SHUTDOWN_TIMEOUT", 15*time.Second),
		UpstreamTimeout: durationEnv("UPSTREAM_TIMEOUT", 10*time.Second),
		CacheTTL:        durationEnv("POLICY_CACHE_TTL", 30*time.Second),
		PolicyChannel:   getenv("POLICY_CHANNEL", "rl:policy-updates"),
	}

	db, err := strconv.Atoi(getenv("REDIS_DB", "0"))
	if err != nil {
		return Config{}, fmt.Errorf("REDIS_DB: %w", err)
	}
	cfg.RedisDB = db
	return cfg, nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func durationEnv(key string, fallback time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return fallback
	}
	return d
}
