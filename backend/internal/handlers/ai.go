package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"mini-sumopod/internal/config"
	"mini-sumopod/internal/middleware"
)

type AIHandler struct {
	DB         *pgxpool.Pool
	Redis      *redis.Client
	Cfg        config.Config
	HTTPClient *http.Client
}

type aiChatRequest struct {
	Prompt string `json:"prompt" binding:"required,min=1,max=4000"`
	Model  string `json:"model"`
}

type openAIChatResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

type AILogItem struct {
	ID               string    `json:"id"`
	Model            string    `json:"model"`
	Prompt           string    `json:"prompt"`
	PromptTokens     int       `json:"prompt_tokens"`
	CompletionTokens int       `json:"completion_tokens"`
	CostIDR          int64     `json:"cost_idr"`
	CreatedAt        time.Time `json:"created_at"`
}

func (h *AIHandler) ListLogs(c *gin.Context) {
	userID := c.GetString(middleware.ContextUserIDKey)

	rows, err := h.DB.Query(c.Request.Context(),
		`SELECT id::text, model, prompt, prompt_tokens, completion_tokens, cost_idr, created_at
		 FROM ai_logs
		 WHERE user_id = $1::uuid
		 ORDER BY created_at DESC
		 LIMIT 30`,
		userID,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load ai logs"})
		return
	}
	defer rows.Close()

	logs := make([]AILogItem, 0)
	for rows.Next() {
		var item AILogItem
		if err := rows.Scan(
			&item.ID, &item.Model, &item.Prompt,
			&item.PromptTokens, &item.CompletionTokens, &item.CostIDR, &item.CreatedAt,
		); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to read ai logs"})
			return
		}
		logs = append(logs, item)
	}

	c.JSON(http.StatusOK, gin.H{
		"default_model":        h.Cfg.AIModel,
		"cost_per_request_idr": h.Cfg.AICostPerRequestIDR,
		"rate_limit_per_min":   h.Cfg.AIRateLimitPerMin,
		"ai_configured":        h.Cfg.AIAPIKey != "",
		"logs":                 logs,
	})
}

func (h *AIHandler) Chat(c *gin.Context) {
	userID := c.GetString(middleware.ContextUserIDKey)

	var req aiChatRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "prompt is required (1-4000 chars)"})
		return
	}
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "prompt cannot be empty"})
		return
	}

	if h.Cfg.AIAPIKey == "" {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "AI_API_KEY is not configured in backend/.env"})
		return
	}

	// 1. Per-user Redis rate limit (fixed 1-minute window)
	remaining, allowed, err := h.checkRateLimit(c.Request.Context(), userID)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "rate limiter unavailable"})
		return
	}
	c.Header("X-RateLimit-Limit", strconv.FormatInt(h.Cfg.AIRateLimitPerMin, 10))
	c.Header("X-RateLimit-Remaining", strconv.FormatInt(remaining, 10))
	if !allowed {
		c.JSON(http.StatusTooManyRequests, gin.H{
			"error": fmt.Sprintf("rate limit exceeded (%d requests/min)", h.Cfg.AIRateLimitPerMin),
		})
		return
	}

	// 2. Atomically reserve/deduct balance before calling upstream (prevents concurrent overspend)
	cost := h.Cfg.AICostPerRequestIDR
	orderID := fmt.Sprintf("AI-%s", strings.ToUpper(uuid.NewString()[:12]))
	newBalance, err := h.deductAIBalance(c.Request.Context(), userID, orderID, cost)
	if err != nil {
		if errors.Is(err, errInsufficientBalance) {
			c.JSON(http.StatusPaymentRequired, gin.H{
				"error": fmt.Sprintf("insufficient balance (need Rp %d)", cost),
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to deduct balance"})
		return
	}

	// 3. Forward request to OpenAI-compatible upstream (Gemini / Groq / OpenRouter)
	model := h.Cfg.AIModel
	if m := strings.TrimSpace(req.Model); m != "" {
		model = m
	}

	aiResp, err := h.callUpstreamAI(c.Request.Context(), model, prompt)
	if err != nil {
		_ = h.refundAIBalance(context.Background(), userID, orderID, cost)
		c.JSON(http.StatusBadGateway, gin.H{"error": "upstream AI error (balance refunded): " + err.Error()})
		return
	}

	reply := ""
	if len(aiResp.Choices) > 0 {
		reply = aiResp.Choices[0].Message.Content
	}
	usedModel := aiResp.Model
	if usedModel == "" {
		usedModel = model
	}

	// 4. Record audit log
	_, _ = h.DB.Exec(c.Request.Context(),
		`INSERT INTO ai_logs (user_id, model, prompt, prompt_tokens, completion_tokens, cost_idr)
		 VALUES ($1::uuid, $2, $3, $4, $5, $6)`,
		userID, usedModel, prompt, aiResp.Usage.PromptTokens, aiResp.Usage.CompletionTokens, cost,
	)

	c.JSON(http.StatusOK, gin.H{
		"reply":                reply,
		"model":                usedModel,
		"cost_idr":             cost,
		"balance_idr":          newBalance,
		"rate_limit_remaining": remaining,
		"usage": gin.H{
			"prompt_tokens":     aiResp.Usage.PromptTokens,
			"completion_tokens": aiResp.Usage.CompletionTokens,
			"total_tokens":      aiResp.Usage.TotalTokens,
		},
	})
}

func (h *AIHandler) checkRateLimit(ctx context.Context, userID string) (remaining int64, allowed bool, err error) {
	if h.Redis == nil {
		return h.Cfg.AIRateLimitPerMin, true, nil
	}
	bucket := time.Now().UTC().Format("200601021504")
	key := fmt.Sprintf("rate:ai:%s:%s", userID, bucket)

	count, err := h.Redis.Incr(ctx, key).Result()
	if err != nil {
		return 0, false, err
	}
	if count == 1 {
		_ = h.Redis.Expire(ctx, key, 65*time.Second).Err()
	}

	if count > h.Cfg.AIRateLimitPerMin {
		return 0, false, nil
	}
	return h.Cfg.AIRateLimitPerMin - count, true, nil
}

func (h *AIHandler) callUpstreamAI(ctx context.Context, model, prompt string) (*openAIChatResponse, error) {
	reqBody := map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "system", "content": "You are a helpful, concise assistant running via the Mini-Sumopod AI Gateway."},
			{"role": "user", "content": prompt},
		},
	}
	raw, _ := json.Marshal(reqBody)

	endpoint := h.Cfg.AIBaseURL + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+h.Cfg.AIAPIKey)

	client := h.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("status %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	var parsed openAIChatResponse
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("decode upstream response: %w", err)
	}
	return &parsed, nil
}

func (h *AIHandler) deductAIBalance(ctx context.Context, userID, orderID string, cost int64) (int64, error) {
	tx, err := h.DB.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var balance int64
	if err := tx.QueryRow(ctx,
		`SELECT balance_idr FROM users WHERE id = $1::uuid FOR UPDATE`, userID,
	).Scan(&balance); err != nil {
		return 0, err
	}
	if balance < cost {
		return 0, errInsufficientBalance
	}

	var newBalance int64
	if err := tx.QueryRow(ctx,
		`UPDATE users SET balance_idr = balance_idr - $1 WHERE id = $2::uuid RETURNING balance_idr`,
		cost, userID,
	).Scan(&newBalance); err != nil {
		return 0, err
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO transactions (user_id, order_id, amount_idr, type, status)
		 VALUES ($1::uuid, $2, $3, 'AI_USAGE', 'PAID')`,
		userID, orderID, cost,
	); err != nil {
		return 0, err
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return newBalance, nil
}

func (h *AIHandler) refundAIBalance(ctx context.Context, userID, originalOrderID string, cost int64) error {
	tx, err := h.DB.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx,
		`UPDATE users SET balance_idr = balance_idr + $1 WHERE id = $2::uuid`,
		cost, userID,
	); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO transactions (user_id, order_id, amount_idr, type, status)
		 VALUES ($1::uuid, $2, $3, 'REFUND', 'PAID')`,
		userID, "REFUND-"+originalOrderID, cost,
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
