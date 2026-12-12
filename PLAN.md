# Mini-Sumopod PoC Plan

Internship test PoC for **Sumopod** (`ariaseta@sumopod.com`) — fast, clean, deterministic 1–2 day build.

## Stack
- **Backend:** Go 1.24 (`gin`), `pgx/v5`, `go-redis/v9`, `golang-jwt/jwt/v5`, `bcrypt`, official Docker Go SDK (`github.com/docker/docker/client`)
- **Frontend:** React + Vite (deployed to Cloudflare Pages)
- **Database:** PostgreSQL (local Docker Compose for dev; Neon/Supabase for live demo)
- **Cache / Rate Limit:** Redis (local Docker Compose for dev; Upstash optional)
- **Compute:** Local Docker Engine via `/var/run/docker.sock`
- **Public Ingress:** Cloudflare Tunnel (`cloudflared`)

## Core Features (4 Requirements)
1. **Auth (`POST /api/auth/register`, `POST /api/auth/login`, `GET /api/me`)**
   - `bcrypt` password hashing + JWT auth middleware
   - New users start with `balance_idr = 0`
2. **Wallet Top-Up (`POST /api/wallet/topup`, `POST /api/webhooks/payment`, `GET /api/wallet/transactions`)**
   - Integrates **Sumopod Managed Payment Sandbox** (`https://api-pay-sandbox.sumopod.com/api/v1/payments`)
   - Webhook verifies `X-Webhook-Token` (and/or Svix headers)
   - Credits `users.balance_idr` inside an atomic Postgres transaction (`SELECT ... FOR UPDATE` + check `status = 'PENDING'`) so duplicate webhooks cannot double-credit
3. **Container Deployment (`POST /api/containers`, `GET /api/containers`, `POST /api/containers/:id/start|stop`, `DELETE /api/containers/:id`)**
   - Strict allowlist of safe preset images (`nginx:alpine`, `traefik/whoami`, `httpd:alpine`)
   - Hard resource isolation: `128MB` RAM, `0.5` CPU (`NanoCPUs: 500_000_000`), `64` PIDs limit, `CapDrop: ["ALL"]`, `no-new-privileges`
   - Auto-assigned host port bound to `127.0.0.1` + optional reverse-proxy route `/c/:id/` so deployed containers are reachable over the same Cloudflare Tunnel HTTPS URL
   - Atomic balance deduction (e.g. Rp 5.000 deploy fee) with automatic refund if Docker fails
4. **Sell AI / "Jualan AI" (`POST /api/ai/chat`, `GET /api/ai/logs`)**
   - Per-user Redis rate limit (`rate:ai:{user_id}`, e.g. 10 req/min)
   - Balance check (`402 Payment Required` if insufficient)
   - OpenAI-compatible upstream proxy (Groq / Gemini / OpenRouter free tier)
   - Deducts metered cost (token-based or flat Rp 50/req) and records in `ai_logs`

## Postgres Schema (4 Tables)
- `users`: `id`, `email`, `password_hash`, `balance_idr` (`CHECK (balance_idr >= 0)`), `created_at`
- `transactions`: `id`, `user_id`, `order_id` (unique), `amount_idr`, `type` (`TOPUP|DEPLOY|AI_USAGE`), `status` (`PENDING|PAID|FAILED`), `created_at`
- `containers`: `id`, `user_id`, `docker_id` (unique), `name`, `image`, `host_port`, `status` (`RUNNING|STOPPED|DELETED`), `created_at`
- `ai_logs`: `id`, `user_id`, `model`, `prompt_tokens`, `completion_tokens`, `cost_idr`, `created_at`

## Build Slices
1. **Slice 1 — Foundation & Auth:** `docker-compose.yml` (Postgres + Redis), SQL migrations, Go server skeleton, Register/Login/Me + JWT middleware.
2. **Slice 2 — Wallet & Sumopod Payment Sandbox:** Top-up endpoint, atomic idempotent webhook handler, test via `cloudflared` tunnel.
3. **Slice 3 — Docker Container Engine:** Docker SDK service with strict limits, CRUD + Start/Stop/Delete, reverse-proxy preview route `/c/:id/`.
4. **Slice 4 — Metered AI Proxy:** Redis rate limiter, upstream AI client (Groq/Gemini/OpenRouter), balance deduction + `ai_logs`.
5. **Slice 5 — React Vite Dashboard & Submission:** Minimal 4-tab UI (Auth, Wallet, Containers, AI Playground), Cloudflare Pages deploy, `README.md`, 60–90s demo recording.
