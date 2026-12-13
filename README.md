# Mini-Sumopod PoC

A lean, working cloud container + metered AI gateway platform built with **Go (Gin)**, **React (Vite)**, **PostgreSQL**, **Redis**, **Docker Engine Go SDK**, and **Sumopod Managed Payment Sandbox**.

## Architecture

```mermaid
flowchart LR
    User["Browser"] --> CF["Cloudflare Workers / Pages - React + Vite"]
    CF -->|"HTTPS + JWT"| Tunnel["Cloudflare Tunnel - cloudflared"]
    Tunnel --> API["Go API Control Plane - Gin :8080"]

    API --> PG[("PostgreSQL 16")]
    API --> Redis[("Redis 7 - Rate Limit")]
    API --> Docker["Docker Engine Go SDK + /c/:id/ Proxy"]
    API --> Pay["Sumopod Payment Sandbox / Mock"]
    API --> AI["Gemini 3.5 Flash Lite - OpenAI Compat"]
```

See [docs/architecture.md](docs/architecture.md) for the full Mermaid flowcharts (Wallet Top-Up & Idempotent Webhook sequence, Hardened Container Deploy & Auto-Refund flow, Metered AI Gateway sequence, and Database ER diagram — all compatible with GitHub and [mermaid.live](https://mermaid.live)).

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
# Edit backend/.env to add your AI_API_KEY (Gemini/Groq/OpenRouter)
# Optionally add SUMOPOD_API_KEY + SUMOPOD_WEBHOOK_TOKEN for live Sumopod Managed Payment Sandbox
# (leaving SUMOPOD_API_KEY empty enables the built-in mock sandbox using the same atomic DB transaction)
cd backend
go run ./cmd/api
```

### 3. Run or Build React + Vite Frontend
```bash
cd frontend
npm install
npm run dev      # dev server at http://localhost:5173
# OR build once so the Go backend serves the UI directly at http://localhost:8080:
npm run build
```

### 4. Expose Publicly via Cloudflare Tunnel (Live Demo & Webhooks)
```bash
cloudflared tunnel --url http://127.0.0.1:8080
```
- When `frontend/dist` is built, the generated `https://*.trycloudflare.com` URL serves the **entire app** (UI + API + `/c/:id/` container previews, with automatic tunnel host detection).
- For live Sumopod Managed Payment Sandbox webhooks, set Webhook URL to `https://<tunnel>.trycloudflare.com/api/webhooks/payment` in Sumopod Dashboard → Managed Payment → Settings → Webhook.
- You can also deploy `frontend/` separately to Cloudflare Pages by setting `VITE_API_BASE_URL=https://<tunnel>.trycloudflare.com` and adding your Pages domain to `CORS_ORIGIN` in `backend/.env`.

### Clean Environment Revert (Optional)
If you installed the local toolchain via `./scripts/setup-env.sh`, you can completely remove Go, Docker, Docker data, and `cloudflared` anytime with:
```bash
./scripts/revert-env.sh
```
