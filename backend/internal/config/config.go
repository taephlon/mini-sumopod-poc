package config

import (
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	Port                  string
	CORSOrigins           []string
	JWTSecret             string
	DatabaseURL           string
	RedisURL              string
	SumopodBaseURL        string
	SumopodAPIKey         string
	SumopodWebhookToken   string
	PublicBaseURL         string
	AIBaseURL             string
	AIAPIKey              string
	AIModel               string
	AICostPerRequestIDR   int64
	AIRateLimitPerMin     int64
	ContainerDeployFeeIDR int64
	ContainerMaxPerUser   int
}

func Load() Config {
	_ = godotenv.Load()

	corsRaw := getEnv("CORS_ORIGIN", "http://localhost:5173")
	var origins []string
	for _, o := range strings.Split(corsRaw, ",") {
		o = strings.TrimSpace(o)
		if o != "" {
			origins = append(origins, o)
		}
	}

	return Config{
		Port:                  getEnv("PORT", "8080"),
		CORSOrigins:           origins,
		JWTSecret:             getEnv("JWT_SECRET", "dev-insecure-jwt-secret-change-in-prod"),
		DatabaseURL:           getEnv("DATABASE_URL", "postgres://sumopod:sumopod_dev@127.0.0.1:5432/sumopod_poc?sslmode=disable"),
		RedisURL:              getEnv("REDIS_URL", "redis://127.0.0.1:6379/0"),
		SumopodBaseURL:        strings.TrimRight(getEnv("SUMOPOD_BASE_URL", "https://api-pay-sandbox.sumopod.com/api/v1"), "/"),
		SumopodAPIKey:         strings.TrimSpace(os.Getenv("SUMOPOD_API_KEY")),
		SumopodWebhookToken:   strings.TrimSpace(os.Getenv("SUMOPOD_WEBHOOK_TOKEN")),
		PublicBaseURL:         strings.TrimRight(getEnv("PUBLIC_BASE_URL", "http://localhost:8080"), "/"),
		AIBaseURL:             strings.TrimRight(getEnv("AI_BASE_URL", "https://generativelanguage.googleapis.com/v1beta/openai"), "/"),
		AIAPIKey:              strings.TrimSpace(os.Getenv("AI_API_KEY")),
		AIModel:               getEnv("AI_MODEL", "gemini-3.5-flash-lite"),
		AICostPerRequestIDR:   getEnvInt64("AI_COST_PER_REQUEST_IDR", 50),
		AIRateLimitPerMin:     getEnvInt64("AI_RATE_LIMIT_PER_MIN", 10),
		ContainerDeployFeeIDR: getEnvInt64("CONTAINER_DEPLOY_FEE_IDR", 5000),
		ContainerMaxPerUser:   int(getEnvInt64("CONTAINER_MAX_PER_USER", 3)),
	}
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getEnvInt64(key string, fallback int64) int64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return fallback
	}
	return n
}
