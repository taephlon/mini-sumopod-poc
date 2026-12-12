# Mini-Sumopod PoC

A lean, working cloud container + metered AI gateway platform built with **Go (Gin)**, **React (Vite)**, **PostgreSQL**, **Redis**, **Docker Engine Go SDK**, and **Sumopod Managed Payment Sandbox**.

## Architecture

```
React + Vite (Cloudflare Pages / Local)
            │ HTTPS + JWT
            ▼
   Go API Control Plane (Gin)
   ├── Auth (bcrypt + JWT)
   ├── Wallet & Sumopod Managed Payment Sandbox Webhook (atomic SELECT ... FOR UPDATE)
   ├── Docker Engine Go SDK (/var/run/docker.sock) + Reverse Proxy (/c/:id/)
   └── Metered AI Gateway (OpenAI-compatible upstream: Gemini / Groq / OpenRouter)
        ├── PostgreSQL (users, transactions, containers, ai_logs)
        └── Redis (per-user fixed-window rate limiter)
```

## Key Engineering Highlights
- **Atomic & Idempotent Billing:** Payment webhooks verify `X-Webhook-Token` (constant-time compare) and credit balances inside a PostgreSQL transaction using `SELECT ... FOR UPDATE`, preventing double-crediting on duplicate webhook deliveries. Database `CHECK (balance_idr >= 0)` enforces non-negative balances at the DB layer.
- **Hardened Container Orchestration:** Uses the official Docker Engine Go SDK (no `os/exec` shelling out) with a strict preset image allowlist (`traefik/whoami`, `nginx:alpine`, `httpd:alpine`), hard limits (`128MB` RAM, `0.5` CPU, `64` PIDs), `no-new-privileges`, `CapDrop: ["ALL"]`, dynamic localhost port binding, automatic fee refund on deploy failure, and a built-in HTTP reverse proxy (`/c/:id/`) so deployed containers are reachable over a single Cloudflare Tunnel URL.
- **Metered AI Proxy:** Per-user Redis rate limiting (`rate:ai:{user_id}:{minute}`), atomic balance reservation with automatic refund on upstream errors, and full token/cost audit logging.

## Quick Start

### 1. Start PostgreSQL + Redis
```bash
docker-compose up -d
```

### 2. Configure & Run Go Backend
```bash
cp backend/.env.example backend/.env
# Edit backend/.env to add your SUMOPOD_API_KEY, SUMOPOD_WEBHOOK_TOKEN, and AI_API_KEY (Gemini/Groq)
cd backend
go run ./cmd/api
```

### 3. Run React + Vite Frontend
```bash
cd frontend
npm install
npm run dev
```
Open `http://localhost:5173`.

### 4. Expose Publicly via Cloudflare Tunnel (for Sumopod Webhooks & Live Demo)
```bash
cloudflared tunnel --url http://127.0.0.1:8080
```
Set the generated `https://*.trycloudflare.com` URL as:
- `PUBLIC_BASE_URL` in `backend/.env`
- Webhook URL `https://<tunnel>.trycloudflare.com/api/webhooks/payment` in Sumopod Dashboard → Managed Payment → Settings → Webhook
- `VITE_API_BASE_URL` when deploying `frontend/` to Cloudflare Pages

### Clean Environment Revert (Optional)
If you installed the local toolchain via `./scripts/setup-env.sh`, you can completely remove Go, Docker, Docker data, and `cloudflared` anytime with:
```bash
./scripts/revert-env.sh
```
