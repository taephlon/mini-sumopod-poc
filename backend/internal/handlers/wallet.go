package handlers

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"mini-sumopod/internal/config"
	"mini-sumopod/internal/middleware"
)

type WalletHandler struct {
	DB         *pgxpool.Pool
	Cfg        config.Config
	HTTPClient *http.Client
}

type topupRequest struct {
	AmountIDR     int64  `json:"amount_idr" binding:"required,min=1000,max=10000000"`
	PaymentMethod string `json:"payment_method"`
}

type TransactionItem struct {
	ID          string    `json:"id"`
	OrderID     string    `json:"order_id"`
	ProviderRef *string   `json:"provider_ref,omitempty"`
	PaymentURL  *string   `json:"payment_url,omitempty"`
	AmountIDR   int64     `json:"amount_idr"`
	Type        string    `json:"type"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
}

func (h *WalletHandler) ListTransactions(c *gin.Context) {
	userID := c.GetString(middleware.ContextUserIDKey)

	var balance int64
	if err := h.DB.QueryRow(c.Request.Context(),
		`SELECT balance_idr FROM users WHERE id = $1::uuid`, userID,
	).Scan(&balance); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch balance"})
		return
	}

	rows, err := h.DB.Query(c.Request.Context(),
		`SELECT id::text, order_id, provider_ref, payment_url, amount_idr, type, status, created_at
		 FROM transactions
		 WHERE user_id = $1::uuid
		 ORDER BY created_at DESC
		 LIMIT 50`,
		userID,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list transactions"})
		return
	}
	defer rows.Close()

	txs := make([]TransactionItem, 0)
	for rows.Next() {
		var item TransactionItem
		if err := rows.Scan(
			&item.ID, &item.OrderID, &item.ProviderRef, &item.PaymentURL,
			&item.AmountIDR, &item.Type, &item.Status, &item.CreatedAt,
		); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to read transactions"})
			return
		}
		txs = append(txs, item)
	}

	c.JSON(http.StatusOK, gin.H{
		"balance_idr":          balance,
		"sandbox_mock_enabled": h.Cfg.SumopodAPIKey == "",
		"transactions":         txs,
	})
}

func (h *WalletHandler) CreateTopup(c *gin.Context) {
	userID := c.GetString(middleware.ContextUserIDKey)

	var req topupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "amount_idr must be between 1,000 and 10,000,000"})
		return
	}

	method := strings.ToUpper(strings.TrimSpace(req.PaymentMethod))
	if method == "" {
		method = "QRIS"
	}

	orderID := fmt.Sprintf("TOPUP-%s", strings.ToUpper(uuid.NewString()[:12]))
	var paymentURL, providerRef string
	mode := "sumopod_sandbox"

	if h.Cfg.SumopodAPIKey != "" {
		urlStr, ref, err := h.callSumopodCreatePayment(c.Request.Context(), orderID, req.AmountIDR, method)
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": "sumopod sandbox error: " + err.Error()})
			return
		}
		paymentURL = urlStr
		providerRef = ref
	} else {
		mode = "local_mock"
		providerRef = "MOCK-" + orderID
		paymentURL = fmt.Sprintf("%s/api/wallet/simulate/%s", resolvePublicBaseURL(c, h.Cfg.PublicBaseURL), orderID)
	}

	var txID string
	var createdAt time.Time
	err := h.DB.QueryRow(c.Request.Context(),
		`INSERT INTO transactions (user_id, order_id, provider_ref, payment_url, amount_idr, type, status)
		 VALUES ($1::uuid, $2, $3, $4, $5, 'TOPUP', 'PENDING')
		 RETURNING id::text, created_at`,
		userID, orderID, providerRef, paymentURL, req.AmountIDR,
	).Scan(&txID, &createdAt)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to record transaction"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"id":               txID,
		"order_id":         orderID,
		"provider_ref":     providerRef,
		"payment_link_url": paymentURL,
		"amount_idr":       req.AmountIDR,
		"status":           "PENDING",
		"mode":             mode,
		"created_at":       createdAt,
	})
}

func (h *WalletHandler) callSumopodCreatePayment(ctx context.Context, orderID string, amount int64, method string) (string, string, error) {
	payload := map[string]any{
		"order_id":                 orderID,
		"amount":                   amount,
		"currency":                 "IDR",
		"payment_method_type_code": method,
	}
	bodyBytes, _ := json.Marshal(payload)

	endpoint := h.Cfg.SumopodBaseURL + "/payments"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("X-Api-Key", h.Cfg.SumopodAPIKey)

	client := h.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("status %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	var parsed map[string]any
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", "", fmt.Errorf("invalid json from sumopod: %w", err)
	}

	// Support both flat responses and {"data": {...}} wrappers.
	source := parsed
	if dataMap, ok := parsed["data"].(map[string]any); ok {
		source = dataMap
	}

	paymentURL := firstString(source, "payment_link_url", "payment_url", "checkout_url", "url")
	providerRef := firstString(source, "payment_id", "id", "reference")
	if paymentURL == "" {
		return "", providerRef, fmt.Errorf("payment_link_url missing in response")
	}
	return paymentURL, providerRef, nil
}

// PaymentWebhook handles Sumopod Managed Payment Sandbox callbacks (payment.completed / payment.failed / payment.expired).
func (h *WalletHandler) PaymentWebhook(c *gin.Context) {
	if h.Cfg.SumopodWebhookToken != "" {
		incoming := c.GetHeader("X-Webhook-Token")
		if len(incoming) == 0 || subtle.ConstantTimeCompare([]byte(incoming), []byte(h.Cfg.SumopodWebhookToken)) != 1 {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid webhook token"})
			return
		}
	}

	var raw map[string]any
	if err := c.ShouldBindJSON(&raw); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid webhook json"})
		return
	}

	eventName := strings.ToLower(firstString(raw, "event", "type"))
	payload := raw
	if dataMap, ok := raw["data"].(map[string]any); ok {
		payload = dataMap
	}

	orderID := firstString(payload, "order_id")
	if orderID == "" {
		orderID = firstString(raw, "order_id")
	}
	status := strings.ToLower(firstString(payload, "status"))
	if status == "" {
		status = strings.ToLower(firstString(raw, "status"))
	}

	if orderID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing order_id"})
		return
	}

	switch {
	case eventName == "payment.completed" || status == "completed" || status == "paid" || status == "settled":
		alreadyProcessed, newBalance, err := h.creditTopupAtomically(c.Request.Context(), orderID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				c.JSON(http.StatusNotFound, gin.H{"error": "order not found"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to credit balance"})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"received":    true,
			"order_id":    orderID,
			"idempotent":  alreadyProcessed,
			"balance_idr": newBalance,
		})

	case eventName == "payment.failed" || eventName == "payment.expired" || status == "failed" || status == "expired":
		_, _ = h.DB.Exec(c.Request.Context(),
			`UPDATE transactions SET status = 'FAILED', updated_at = NOW()
			 WHERE order_id = $1 AND status = 'PENDING'`,
			orderID,
		)
		c.JSON(http.StatusOK, gin.H{"received": true, "order_id": orderID, "status": "FAILED"})

	default:
		c.JSON(http.StatusOK, gin.H{"received": true, "ignored": true})
	}
}

// SimulateLocalTopup lets you test the full atomic top-up flow locally when SUMOPOD_API_KEY is unset.
func (h *WalletHandler) SimulateLocalTopup(c *gin.Context) {
	if h.Cfg.SumopodAPIKey != "" {
		c.JSON(http.StatusForbidden, gin.H{"error": "local mock disabled when SUMOPOD_API_KEY is configured"})
		return
	}
	userID := c.GetString(middleware.ContextUserIDKey)
	orderID := c.Param("order_id")

	// Verify ownership before simulating
	var ownerID string
	err := h.DB.QueryRow(c.Request.Context(),
		`SELECT user_id::text FROM transactions WHERE order_id = $1 AND type = 'TOPUP'`, orderID,
	).Scan(&ownerID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "order not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "database error"})
		return
	}
	if ownerID != userID {
		c.JSON(http.StatusForbidden, gin.H{"error": "not your order"})
		return
	}

	alreadyProcessed, newBalance, err := h.creditTopupAtomically(c.Request.Context(), orderID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to credit balance"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"order_id":    orderID,
		"status":      "PAID",
		"idempotent":  alreadyProcessed,
		"balance_idr": newBalance,
	})
}

// creditTopupAtomically locks the transaction row with SELECT ... FOR UPDATE,
// verifies it is still PENDING, marks it PAID, and credits users.balance_idr in one DB transaction.
func (h *WalletHandler) creditTopupAtomically(ctx context.Context, orderID string) (bool, int64, error) {
	tx, err := h.DB.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return false, 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var userID, status string
	var amount int64
	err = tx.QueryRow(ctx,
		`SELECT user_id::text, amount_idr, status
		 FROM transactions
		 WHERE order_id = $1 AND type = 'TOPUP'
		 FOR UPDATE`,
		orderID,
	).Scan(&userID, &amount, &status)
	if err != nil {
		return false, 0, err
	}

	if status != "PENDING" {
		var currentBalance int64
		_ = tx.QueryRow(ctx, `SELECT balance_idr FROM users WHERE id = $1::uuid`, userID).Scan(&currentBalance)
		if err := tx.Commit(ctx); err != nil {
			return false, 0, err
		}
		return true, currentBalance, nil
	}

	if _, err := tx.Exec(ctx,
		`UPDATE transactions SET status = 'PAID', updated_at = NOW() WHERE order_id = $1`,
		orderID,
	); err != nil {
		return false, 0, err
	}

	var newBalance int64
	if err := tx.QueryRow(ctx,
		`UPDATE users SET balance_idr = balance_idr + $1 WHERE id = $2::uuid RETURNING balance_idr`,
		amount, userID,
	).Scan(&newBalance); err != nil {
		return false, 0, err
	}

	if err := tx.Commit(ctx); err != nil {
		return false, 0, err
	}
	return false, newBalance, nil
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}
