# Mini-Sumopod Architecture & Flow Diagrams

All diagrams below use standard **Mermaid** syntax — they render natively on GitHub and can be pasted directly into [mermaid.live](https://mermaid.live) (to export PNG/SVG) or imported into Miro / Notion for presentation slides.

---

## 1. System Architecture

```mermaid
flowchart TD
    User["User Browser"] -->|HTTPS| CFEdge["Cloudflare Workers / Pages - React + Vite Console"]
    CFEdge -->|"HTTPS + JWT + CORS"| Tunnel["Cloudflare Tunnel - cloudflared"]
    User -->|"Live Preview /c/:id/"| Tunnel

    Tunnel --> API["Go Control Plane - Gin :8080"]

    subgraph CoreModules["API Modules"]
        Auth["Auth Service - bcrypt + JWT"]
        Wallet["Wallet & Billing - Sandbox / Local Mock"]
        Orchestrator["Container Orchestrator - Docker Go SDK + Proxy"]
        AIGW["Metered AI Gateway - OpenAI-Compatible Proxy"]
    end

    API --> Auth
    API --> Wallet
    API --> Orchestrator
    API --> AIGW

    Auth --> PG[("PostgreSQL 16")]
    Wallet --> PG
    Wallet -->|"Create QRIS / Webhook"| SumopodPay["Sumopod Managed Payment Sandbox"]
    Orchestrator --> PG
    Orchestrator -->|"/var/run/docker.sock"| Docker["Local Docker Engine - 128MB / 0.5 vCPU / 64 PIDs / CapDrop ALL"]
    AIGW --> PG
    AIGW -->|"Rate Limit 10 req/min"| Redis[("Redis 7")]
    AIGW -->|"Bearer AI_API_KEY"| LLM["Upstream AI - Gemini 3.5 Flash Lite"]
```

---

## 2. Wallet Top-Up & Idempotent Webhook Flow

Prevents double-crediting even if a payment webhook fires multiple times concurrently.

```mermaid
sequenceDiagram
    autonumber
    actor User
    participant UI as React Console
    participant API as Go Wallet Handler
    participant DB as PostgreSQL
    participant Pay as Sumopod Sandbox / Mock

    User->>UI: Request Top-Up (e.g. Rp 25.000 QRIS)
    UI->>API: POST /api/wallet/topup (JWT)
    API->>Pay: Create payment order (or mock ref)
    Pay-->>API: payment_url + provider_ref
    API->>DB: INSERT transactions (status = PENDING)
    API-->>UI: 201 Created (order_id, payment_url)

    User->>Pay: Complete QRIS payment (or click Simulate)
    Pay->>API: POST /api/webhooks/payment (X-Webhook-Token)
    API->>API: Constant-time verify X-Webhook-Token

    rect rgb(245, 245, 245)
        Note over API,DB: Atomic Serializable Transaction
        API->>DB: BEGIN TX
        API->>DB: SELECT status FROM transactions WHERE order_id = $1 FOR UPDATE
        alt status == PENDING
            API->>DB: UPDATE transactions SET status = PAID
            API->>DB: UPDATE users SET balance_idr = balance_idr + amount
            API->>DB: COMMIT
            API-->>Pay: 200 OK (credited)
        else already PAID (duplicate webhook)
            API->>DB: ROLLBACK / No-op
            API-->>Pay: 200 OK (already processed)
        end
    end
```

---

## 3. Hardened Container Deployment & Auto-Refund Flow

Balances are deducted atomically before touching Docker, and automatically refunded if container startup or DB persistence fails.

```mermaid
flowchart TD
    Req["POST /api/containers - name, image"] --> AuthCheck["Verify JWT Token"]
    AuthCheck --> Validate["Validate slug regex + Preset Image Allowlist"]
    Validate -->|Invalid| Err400["400 Bad Request"]
    Validate -->|Valid| Quota["Check active containers less than 3"]
    Quota -->|Limit reached| Err409["409 Conflict"]
    Quota -->|OK| Deduct["Atomic TX: SELECT user FOR UPDATE + Deduct Rp 5.000 + Log DEPLOY"]
    Deduct -->|Insufficient balance| Err402["402 Payment Required"]
    Deduct -->|Deducted| DockerRun["Docker Go SDK: Pull & Start Container - 128MB, 0.5 CPU, 64 PIDs, CapDrop ALL, 127.0.0.1"]
    DockerRun -->|Docker error| Refund1["Atomic TX: Refund Rp 5.000 + Log REFUND"]
    Refund1 --> Err502["502 Bad Gateway"]
    DockerRun -->|Running| SaveDB["INSERT INTO containers"]
    SaveDB -->|DB error| Cleanup["Delete container + Atomic Refund Rp 5.000"]
    Cleanup --> Err500["500 Internal Error"]
    SaveDB -->|Saved| Done["201 Created - Live Preview at /c/:id/"]
```

---

## 4. Metered AI Gateway ("Jualan AI") Flow

Combines Redis per-user rate limiting, atomic pre-deduction, automatic upstream-failure refund, and token usage audit logging.

```mermaid
sequenceDiagram
    autonumber
    actor User
    participant API as Go AI Handler
    participant Redis as Redis 7
    participant DB as PostgreSQL
    participant LLM as Gemini OpenAI-Compat API

    User->>API: POST /api/ai/chat (JWT + prompt)
    API->>Redis: INCR rate:ai:{user_id}:{YYYYMMDDHHMM} (TTL 65s)
    alt count > 10 req/min
        API-->>User: 429 Too Many Requests
    else within quota
        API->>DB: BEGIN TX -> SELECT balance_idr FOR UPDATE
        alt balance_idr < Rp 50
            API->>DB: ROLLBACK
            API-->>User: 402 Payment Required
        else sufficient balance
            API->>DB: Deduct Rp 50 + INSERT transactions (AI_USAGE) + COMMIT
            API->>LLM: POST /chat/completions (gemini-3.5-flash-lite)
            alt Upstream 200 OK
                LLM-->>API: assistant reply + token usage
                API->>DB: INSERT INTO ai_logs (tokens, cost_idr)
                API-->>User: 200 OK (reply, usage, new balance)
            else Upstream timeout / error
                API->>DB: Atomic TX: Refund Rp 50 + Log REFUND
                API-->>User: 502 Bad Gateway (balance refunded)
            end
        end
    end
```

---

## 5. Database Schema (Entity-Relationship)

```mermaid
erDiagram
    USERS ||--o{ TRANSACTIONS : has
    USERS ||--o{ CONTAINERS : owns
    USERS ||--o{ AI_LOGS : generates

    USERS {
        uuid id PK
        text email UK
        text password_hash
        bigint balance_idr "CHECK >= 0"
        timestamptz created_at
    }

    TRANSACTIONS {
        uuid id PK
        uuid user_id FK
        text order_id UK
        text provider_ref
        text payment_url
        bigint amount_idr
        text type "TOPUP, DEPLOY, AI_USAGE, REFUND"
        text status "PENDING, PAID, FAILED"
        timestamptz created_at
        timestamptz updated_at
    }

    CONTAINERS {
        uuid id PK
        uuid user_id FK
        text docker_id UK
        text name
        text image
        int host_port
        text status "RUNNING, STOPPED, DELETED"
        timestamptz created_at
        timestamptz updated_at
    }

    AI_LOGS {
        uuid id PK
        uuid user_id FK
        text model
        text prompt
        int prompt_tokens
        int completion_tokens
        bigint cost_idr
        timestamptz created_at
    }
```
