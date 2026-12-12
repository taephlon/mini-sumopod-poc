package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"mini-sumopod/internal/config"
	"mini-sumopod/internal/db"
	"mini-sumopod/internal/handlers"
	"mini-sumopod/internal/middleware"
	"mini-sumopod/internal/services"
)

func main() {
	cfg := config.Load()
	ctx := context.Background()

	pgPool, err := db.ConnectPostgres(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("postgres init failed: %v", err)
	}
	defer pgPool.Close()
	log.Println("postgres connected & schema verified")

	redisClient, err := db.ConnectRedis(ctx, cfg.RedisURL)
	if err != nil {
		log.Fatalf("redis init failed: %v", err)
	}
	defer func() { _ = redisClient.Close() }()
	log.Println("redis connected")

	var dockerSvc *services.DockerService
	ds, err := services.NewDockerService()
	if err != nil {
		log.Printf("WARNING: docker client init failed: %v", err)
	} else {
		pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		if pingErr := ds.Ping(pingCtx); pingErr != nil {
			log.Printf("WARNING: docker daemon unreachable (%v) — container endpoints will return 503 until docker.sock is accessible", pingErr)
			_ = ds.Close()
		} else {
			dockerSvc = ds
			defer func() { _ = dockerSvc.Close() }()
			log.Println("docker engine connected")
		}
		cancel()
	}

	httpClient := &http.Client{Timeout: 30 * time.Second}

	authH := &handlers.AuthHandler{DB: pgPool, JWTSecret: cfg.JWTSecret}
	walletH := &handlers.WalletHandler{DB: pgPool, Cfg: cfg, HTTPClient: httpClient}
	containerH := &handlers.ContainerHandler{DB: pgPool, Docker: dockerSvc, Cfg: cfg}
	aiH := &handlers.AIHandler{DB: pgPool, Redis: redisClient, Cfg: cfg, HTTPClient: httpClient}

	r := gin.Default()
	r.Use(middleware.CORS(cfg.CORSOrigins))

	// Public health check
	r.GET("/api/health", func(c *gin.Context) {
		pgOK := pgPool.Ping(c.Request.Context()) == nil
		redisOK := redisClient.Ping(c.Request.Context()).Err() == nil
		dockerOK := dockerSvc != nil && dockerSvc.Ping(c.Request.Context()) == nil

		paymentMode := "local_mock"
		if cfg.SumopodAPIKey != "" {
			paymentMode = "sumopod_sandbox"
		}

		c.JSON(http.StatusOK, gin.H{
			"status":        "ok",
			"postgres":      pgOK,
			"redis":         redisOK,
			"docker":        dockerOK,
			"payment_mode":  paymentMode,
			"ai_configured": cfg.AIAPIKey != "",
			"ai_model":      cfg.AIModel,
		})
	})

	// Public auth & payment webhook routes
	r.POST("/api/auth/register", authH.Register)
	r.POST("/api/auth/login", authH.Login)
	r.POST("/api/webhooks/payment", walletH.PaymentWebhook)
	r.GET("/api/containers/presets", containerH.ListPresets)

	// Public reverse-proxy preview for running containers (works through single Cloudflare Tunnel!)
	r.Any("/c/:id", containerH.ProxyContainer)
	r.Any("/c/:id/*path", containerH.ProxyContainer)

	// Protected API routes
	authed := r.Group("/api", middleware.AuthRequired(cfg.JWTSecret))
	{
		authed.GET("/me", authH.Me)

		// Wallet
		authed.GET("/wallet/transactions", walletH.ListTransactions)
		authed.POST("/wallet/topup", walletH.CreateTopup)
		authed.POST("/wallet/simulate/:order_id", walletH.SimulateLocalTopup)

		// Containers
		authed.GET("/containers", containerH.List)
		authed.POST("/containers", containerH.Deploy)
		authed.POST("/containers/:id/start", containerH.Start)
		authed.POST("/containers/:id/stop", containerH.Stop)
		authed.DELETE("/containers/:id", containerH.Delete)

		// Metered AI Proxy
		authed.GET("/ai/logs", aiH.ListLogs)
		authed.POST("/ai/chat", aiH.Chat)
	}

	// Serve built React frontend at / when frontend/dist is present (so a single
	// Cloudflare Tunnel URL serves the UI, API, and /c/:id/ container previews).
	if distDir := findFrontendDistDir(); distDir != "" {
		log.Printf("serving frontend UI from %s", distDir)
		indexPath := filepath.Join(distDir, "index.html")
		r.Static("/assets", filepath.Join(distDir, "assets"))
		r.GET("/", func(c *gin.Context) {
			c.File(indexPath)
		})
		r.NoRoute(func(c *gin.Context) {
			p := c.Request.URL.Path
			if strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/c/") {
				c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
				return
			}
			clean := filepath.Clean(strings.TrimPrefix(p, "/"))
			candidate := filepath.Join(distDir, clean)
			if rel, err := filepath.Rel(distDir, candidate); err == nil && !strings.HasPrefix(rel, "..") {
				if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
					c.File(candidate)
					return
				}
			}
			c.File(indexPath)
		})
	}

	addr := ":" + cfg.Port
	log.Printf("Mini-Sumopod API listening on %s", addr)
	if err := r.Run(addr); err != nil {
		log.Fatalf("server exited: %v", err)
	}
}

func findFrontendDistDir() string {
	candidates := []string{
		strings.TrimSpace(os.Getenv("FRONTEND_DIST_DIR")),
		"../frontend/dist",
		"./frontend/dist",
	}
	for _, dir := range candidates {
		if dir == "" {
			continue
		}
		if info, err := os.Stat(filepath.Join(dir, "index.html")); err == nil && !info.IsDir() {
			if abs, err := filepath.Abs(dir); err == nil {
				return abs
			}
			return dir
		}
	}
	return ""
}
