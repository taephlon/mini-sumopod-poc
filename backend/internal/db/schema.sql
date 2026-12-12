-- Mini-Sumopod PoC Schema (PostgreSQL 16)
-- Idempotent so it can run safely via docker-entrypoint-initdb.d or app startup.

CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE IF NOT EXISTS users (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email         TEXT UNIQUE NOT NULL,
    password_hash TEXT NOT NULL,
    balance_idr   BIGINT NOT NULL DEFAULT 0 CHECK (balance_idr >= 0),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS transactions (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id          UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    order_id         TEXT UNIQUE NOT NULL,
    provider_ref     TEXT,
    payment_url      TEXT,
    amount_idr       BIGINT NOT NULL,
    type             TEXT NOT NULL CHECK (type IN ('TOPUP', 'DEPLOY', 'REFUND', 'AI_USAGE')),
    status           TEXT NOT NULL CHECK (status IN ('PENDING', 'PAID', 'FAILED')),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS containers (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    docker_id   TEXT UNIQUE NOT NULL,
    name        TEXT NOT NULL,
    image       TEXT NOT NULL,
    host_port   INT NOT NULL,
    status      TEXT NOT NULL CHECK (status IN ('RUNNING', 'STOPPED', 'DELETED')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS ai_logs (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id           UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    model             TEXT NOT NULL,
    prompt            TEXT NOT NULL,
    prompt_tokens     INT NOT NULL DEFAULT 0,
    completion_tokens INT NOT NULL DEFAULT 0,
    cost_idr          BIGINT NOT NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_transactions_user ON transactions(user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_containers_user ON containers(user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_ai_logs_user ON ai_logs(user_id, created_at DESC);
