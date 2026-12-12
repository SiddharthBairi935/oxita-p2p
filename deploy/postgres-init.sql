-- Oxita P2P schema is also applied automatically by the signaling service.
-- This file is provided for operators who manage schema migrations separately.
CREATE TABLE IF NOT EXISTS p2p_devices (
 device_id TEXT PRIMARY KEY,
 tenant_id TEXT NOT NULL,
 display_name TEXT NOT NULL,
 endpoint_type TEXT NOT NULL CHECK (endpoint_type IN ('camera','gateway')),
 created_at TIMESTAMPTZ NOT NULL,
 token_hash TEXT NOT NULL,
 revoked_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS p2p_devices_tenant_idx ON p2p_devices(tenant_id);
CREATE TABLE IF NOT EXISTS p2p_sessions (
 session_id TEXT PRIMARY KEY,
 tenant_id TEXT NOT NULL,
 device_id TEXT NOT NULL REFERENCES p2p_devices(device_id) ON DELETE CASCADE,
 client_hash TEXT NOT NULL,
 expires_at TIMESTAMPTZ NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS p2p_sessions_expiry_idx ON p2p_sessions(expires_at);

CREATE TABLE IF NOT EXISTS p2p_audit_events (
 event_id BIGSERIAL PRIMARY KEY,
 action TEXT NOT NULL,
 actor_kind TEXT NOT NULL,
 actor_id TEXT NOT NULL DEFAULT '',
 tenant_id TEXT NOT NULL DEFAULT '',
 device_id TEXT NOT NULL DEFAULT '',
 session_id TEXT NOT NULL DEFAULT '',
 metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
 occurred_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS p2p_audit_tenant_time_idx ON p2p_audit_events(tenant_id, occurred_at DESC);
CREATE INDEX IF NOT EXISTS p2p_audit_device_time_idx ON p2p_audit_events(device_id, occurred_at DESC);
