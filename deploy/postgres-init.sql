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
