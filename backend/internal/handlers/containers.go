package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"mini-sumopod/internal/config"
	"mini-sumopod/internal/middleware"
	"mini-sumopod/internal/services"
)

var validNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,30}$`)

type ContainerHandler struct {
	DB     *pgxpool.Pool
	Docker *services.DockerService
	Cfg    config.Config
}

type deployContainerRequest struct {
	Name  string `json:"name" binding:"required"`
	Image string `json:"image" binding:"required"`
}

type ContainerItem struct {
	ID         string    `json:"id"`
	DockerID   string    `json:"docker_id"`
	Name       string    `json:"name"`
	Image      string    `json:"image"`
	HostPort   int       `json:"host_port"`
	Status     string    `json:"status"`
	PreviewURL string    `json:"preview_url"`
	CreatedAt  time.Time `json:"created_at"`
}

func (h *ContainerHandler) ListPresets(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"deploy_fee_idr": h.Cfg.ContainerDeployFeeIDR,
		"max_per_user":   h.Cfg.ContainerMaxPerUser,
		"limits": gin.H{
			"memory_mb": 128,
			"cpu":       0.5,
			"pids":      64,
		},
		"presets": services.AllowedPresets,
	})
}

func (h *ContainerHandler) List(c *gin.Context) {
	userID := c.GetString(middleware.ContextUserIDKey)

	rows, err := h.DB.Query(c.Request.Context(),
		`SELECT id::text, docker_id, name, image, host_port, status, created_at
		 FROM containers
		 WHERE user_id = $1::uuid AND status != 'DELETED'
		 ORDER BY created_at DESC`,
		userID,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list containers"})
		return
	}
	defer rows.Close()

	items := make([]ContainerItem, 0)
	for rows.Next() {
		var it ContainerItem
		if err := rows.Scan(&it.ID, &it.DockerID, &it.Name, &it.Image, &it.HostPort, &it.Status, &it.CreatedAt); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to read containers"})
			return
		}
		// Reconcile live Docker state if daemon is reachable
		if h.Docker != nil {
			if liveState, err := h.Docker.InspectState(c.Request.Context(), it.DockerID); err == nil && liveState != it.Status {
				it.Status = liveState
				_, _ = h.DB.Exec(c.Request.Context(),
					`UPDATE containers SET status = $1, updated_at = NOW() WHERE id = $2::uuid`,
					liveState, it.ID,
				)
			}
		}
		it.PreviewURL = fmt.Sprintf("%s/c/%s/", resolvePublicBaseURL(c, h.Cfg.PublicBaseURL), it.ID)
		items = append(items, it)
	}

	c.JSON(http.StatusOK, gin.H{"containers": items})
}

func (h *ContainerHandler) Deploy(c *gin.Context) {
	if h.Docker == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "docker engine not connected"})
		return
	}

	userID := c.GetString(middleware.ContextUserIDKey)
	var req deployContainerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name and image are required"})
		return
	}

	cleanName := strings.ToLower(strings.TrimSpace(req.Name))
	if !validNameRe.MatchString(cleanName) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name must be 2-31 lowercase alphanumeric/hyphen characters"})
		return
	}

	preset, ok := services.FindPreset(req.Image)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "image is not in the allowed preset list"})
		return
	}

	// Atomically check active quota & deduct deploy fee before launching container
	deployOrderID := fmt.Sprintf("DEPLOY-%s", strings.ToUpper(uuid.NewString()[:12]))
	newBalance, err := h.chargeDeployFee(c.Request.Context(), userID, deployOrderID)
	if err != nil {
		switch {
		case errors.Is(err, errInsufficientBalance):
			c.JSON(http.StatusPaymentRequired, gin.H{
				"error": fmt.Sprintf("insufficient balance (need Rp %d)", h.Cfg.ContainerDeployFeeIDR),
			})
		case errors.Is(err, errQuotaExceeded):
			c.JSON(http.StatusTooManyRequests, gin.H{
				"error": fmt.Sprintf("container limit reached (max %d active containers)", h.Cfg.ContainerMaxPerUser),
			})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "billing error: " + err.Error()})
		}
		return
	}

	dockerContainerName := fmt.Sprintf("msp-%s-%s", cleanName, uuid.NewString()[:8])
	deployCtx, cancel := context.WithTimeout(c.Request.Context(), 90*time.Second)
	defer cancel()

	res, err := h.Docker.DeployPreset(deployCtx, userID, dockerContainerName, preset)
	if err != nil {
		// Automatic refund if Docker failed
		_ = h.refundDeployFee(context.Background(), userID, deployOrderID)
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to deploy container (balance refunded): " + err.Error()})
		return
	}

	var item ContainerItem
	err = h.DB.QueryRow(c.Request.Context(),
		`INSERT INTO containers (user_id, docker_id, name, image, host_port, status)
		 VALUES ($1::uuid, $2, $3, $4, $5, 'RUNNING')
		 RETURNING id::text, docker_id, name, image, host_port, status, created_at`,
		userID, res.DockerID, cleanName, preset.Image, res.HostPort,
	).Scan(&item.ID, &item.DockerID, &item.Name, &item.Image, &item.HostPort, &item.Status, &item.CreatedAt)
	if err != nil {
		_ = h.Docker.Delete(context.Background(), res.DockerID)
		_ = h.refundDeployFee(context.Background(), userID, deployOrderID)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save container record"})
		return
	}

	item.PreviewURL = fmt.Sprintf("%s/c/%s/", resolvePublicBaseURL(c, h.Cfg.PublicBaseURL), item.ID)
	c.JSON(http.StatusCreated, gin.H{
		"container":   item,
		"balance_idr": newBalance,
	})
}

func (h *ContainerHandler) Start(c *gin.Context) {
	h.lifecycleAction(c, "start")
}

func (h *ContainerHandler) Stop(c *gin.Context) {
	h.lifecycleAction(c, "stop")
}

func (h *ContainerHandler) Delete(c *gin.Context) {
	h.lifecycleAction(c, "delete")
}

func (h *ContainerHandler) lifecycleAction(c *gin.Context, action string) {
	if h.Docker == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "docker engine not connected"})
		return
	}

	userID := c.GetString(middleware.ContextUserIDKey)
	containerID := c.Param("id")

	var dockerID, currentStatus string
	var hostPort int
	err := h.DB.QueryRow(c.Request.Context(),
		`SELECT docker_id, status, host_port
		 FROM containers
		 WHERE id = $1::uuid AND user_id = $2::uuid AND status != 'DELETED'`,
		containerID, userID,
	).Scan(&dockerID, &currentStatus, &hostPort)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "container not found"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid container id"})
		return
	}

	switch action {
	case "start":
		newPort, err := h.Docker.Start(c.Request.Context(), dockerID)
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": "docker start failed: " + err.Error()})
			return
		}
		if newPort > 0 {
			hostPort = newPort
		}
		_, _ = h.DB.Exec(c.Request.Context(),
			`UPDATE containers SET status = 'RUNNING', host_port = $1, updated_at = NOW() WHERE id = $2::uuid`,
			hostPort, containerID,
		)
		c.JSON(http.StatusOK, gin.H{"id": containerID, "status": "RUNNING", "host_port": hostPort})

	case "stop":
		if err := h.Docker.Stop(c.Request.Context(), dockerID); err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": "docker stop failed: " + err.Error()})
			return
		}
		_, _ = h.DB.Exec(c.Request.Context(),
			`UPDATE containers SET status = 'STOPPED', updated_at = NOW() WHERE id = $1::uuid`,
			containerID,
		)
		c.JSON(http.StatusOK, gin.H{"id": containerID, "status": "STOPPED"})

	case "delete":
		_ = h.Docker.Delete(c.Request.Context(), dockerID)
		_, _ = h.DB.Exec(c.Request.Context(),
			`UPDATE containers SET status = 'DELETED', updated_at = NOW() WHERE id = $1::uuid`,
			containerID,
		)
		c.JSON(http.StatusOK, gin.H{"id": containerID, "status": "DELETED"})
	}
}

// ProxyContainer forwards public HTTP traffic from /c/:id/*path to the running container's 127.0.0.1:<host_port>.
func (h *ContainerHandler) ProxyContainer(c *gin.Context) {
	containerID := c.Param("id")
	var hostPort int
	var status string
	err := h.DB.QueryRow(c.Request.Context(),
		`SELECT host_port, status FROM containers WHERE id = $1::uuid`,
		containerID,
	).Scan(&hostPort, &status)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "container not found"})
		return
	}
	if status != "RUNNING" || hostPort <= 0 {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "container is not running"})
		return
	}

	target, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", hostPort))
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.Director = func(req *http.Request) {
		req.URL.Scheme = target.Scheme
		req.URL.Host = target.Host
		subPath := c.Param("path")
		if subPath == "" {
			subPath = "/"
		}
		req.URL.Path = subPath
		req.Host = target.Host
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, proxyErr error) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":"container unreachable"}`))
	}
	proxy.ServeHTTP(c.Writer, c.Request)
}

var (
	errInsufficientBalance = errors.New("insufficient balance")
	errQuotaExceeded       = errors.New("quota exceeded")
)

func (h *ContainerHandler) chargeDeployFee(ctx context.Context, userID, orderID string) (int64, error) {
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

	var activeCount int
	if err := tx.QueryRow(ctx,
		`SELECT COUNT(*) FROM containers WHERE user_id = $1::uuid AND status != 'DELETED'`, userID,
	).Scan(&activeCount); err != nil {
		return 0, err
	}
	if activeCount >= h.Cfg.ContainerMaxPerUser {
		return 0, errQuotaExceeded
	}
	if balance < h.Cfg.ContainerDeployFeeIDR {
		return 0, errInsufficientBalance
	}

	var newBalance int64
	if err := tx.QueryRow(ctx,
		`UPDATE users SET balance_idr = balance_idr - $1 WHERE id = $2::uuid RETURNING balance_idr`,
		h.Cfg.ContainerDeployFeeIDR, userID,
	).Scan(&newBalance); err != nil {
		return 0, err
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO transactions (user_id, order_id, amount_idr, type, status)
		 VALUES ($1::uuid, $2, $3, 'DEPLOY', 'PAID')`,
		userID, orderID, h.Cfg.ContainerDeployFeeIDR,
	); err != nil {
		return 0, err
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return newBalance, nil
}

func (h *ContainerHandler) refundDeployFee(ctx context.Context, userID, originalOrderID string) error {
	tx, err := h.DB.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx,
		`UPDATE users SET balance_idr = balance_idr + $1 WHERE id = $2::uuid`,
		h.Cfg.ContainerDeployFeeIDR, userID,
	); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO transactions (user_id, order_id, amount_idr, type, status)
		 VALUES ($1::uuid, $2, $3, 'REFUND', 'PAID')`,
		userID, "REFUND-"+originalOrderID, h.Cfg.ContainerDeployFeeIDR,
	); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// resolvePublicBaseURL returns configured PUBLIC_BASE_URL when explicitly set to a
// non-local host; otherwise it infers scheme + host from the incoming request (e.g.
// Cloudflare Tunnel's X-Forwarded-Proto + Host) so preview links stay valid automatically.
func resolvePublicBaseURL(c *gin.Context, configured string) string {
	base := strings.TrimRight(strings.TrimSpace(configured), "/")
	isLocalCfg := base == "" || strings.Contains(base, "localhost") || strings.Contains(base, "127.0.0.1")
	if !isLocalCfg {
		return base
	}
	host := strings.TrimSpace(c.Request.Host)
	if host != "" && !strings.HasPrefix(host, "localhost") && !strings.HasPrefix(host, "127.0.0.1") {
		scheme := "http"
		if strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https") || c.Request.TLS != nil {
			scheme = "https"
		}
		return scheme + "://" + host
	}
	return base
}
