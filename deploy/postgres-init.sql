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
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 owner_instance_id TEXT NOT NULL DEFAULT '',
 client_instance_id TEXT NOT NULL DEFAULT '',
 client_connection_id TEXT NOT NULL DEFAULT '',
 client_lease_until TIMESTAMPTZ
);
ALTER TABLE p2p_sessions ADD COLUMN IF NOT EXISTS client_instance_id TEXT NOT NULL DEFAULT '';
ALTER TABLE p2p_sessions ADD COLUMN IF NOT EXISTS client_connection_id TEXT NOT NULL DEFAULT '';
ALTER TABLE p2p_sessions ADD COLUMN IF NOT EXISTS client_lease_until TIMESTAMPTZ;
ALTER TABLE p2p_sessions ADD COLUMN IF NOT EXISTS owner_instance_id TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS p2p_sessions_expiry_idx ON p2p_sessions(expires_at);
CREATE TABLE IF NOT EXISTS p2p_rate_limits (
 rate_key TEXT PRIMARY KEY,
 window_started_at TIMESTAMPTZ NOT NULL,
 request_count INTEGER NOT NULL CHECK (request_count > 0)
);
CREATE INDEX IF NOT EXISTS p2p_rate_limits_window_idx ON p2p_rate_limits(window_started_at);

CREATE TABLE IF NOT EXISTS p2p_audit_events (
 event_id BIGSERIAL PRIMARY KEY,
 action TEXT NOT NULL,
 actor_kind TEXT NOT NULL,
 actor_id TEXT NOT NULL DEFAULT '',
 tenant_id TEXT NOT NULL DEFAULT '',
 device_id TEXT NOT NULL DEFAULT '',
 session_id TEXT NOT NULL DEFAULT '',
 metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
 occurred_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 previous_hash BYTEA,
 event_hash BYTEA
);
CREATE INDEX IF NOT EXISTS p2p_audit_tenant_time_idx ON p2p_audit_events(tenant_id, occurred_at DESC);
CREATE INDEX IF NOT EXISTS p2p_audit_device_time_idx ON p2p_audit_events(device_id, occurred_at DESC);

CREATE TABLE IF NOT EXISTS p2p_device_presence (
 device_id TEXT PRIMARY KEY REFERENCES p2p_devices(device_id) ON DELETE CASCADE,
 instance_id TEXT NOT NULL, connection_id TEXT NOT NULL, lease_until TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS p2p_device_presence_lease_idx ON p2p_device_presence(lease_until);
CREATE TABLE IF NOT EXISTS p2p_signal_queue (
 message_id BIGSERIAL PRIMARY KEY, target_instance_id TEXT NOT NULL,
 target_kind TEXT NOT NULL CHECK (target_kind IN ('device','client')),
 target_id TEXT NOT NULL, session_id TEXT NOT NULL, payload JSONB NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), expires_at TIMESTAMPTZ NOT NULL,
 claimed_until TIMESTAMPTZ, attempts INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS p2p_signal_queue_delivery_idx ON p2p_signal_queue(target_instance_id,claimed_until,message_id);
CREATE TABLE IF NOT EXISTS p2p_tenant_quotas (
 tenant_id TEXT PRIMARY KEY, device_limit INTEGER NOT NULL CHECK (device_limit BETWEEN 1 AND 1000000),
 session_limit INTEGER NOT NULL CHECK (session_limit BETWEEN 1 AND 1000000), updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE OR REPLACE FUNCTION p2p_audit_immutable_guard() RETURNS trigger AS $p2p$
BEGIN
 IF TG_OP='DELETE' AND current_setting('oxita.audit_maintenance',true)='on' THEN RETURN OLD; END IF;
 RAISE EXCEPTION 'p2p audit events are append-only';
END;
$p2p$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS p2p_audit_immutable ON p2p_audit_events;
CREATE TRIGGER p2p_audit_immutable BEFORE UPDATE OR DELETE ON p2p_audit_events FOR EACH ROW EXECUTE FUNCTION p2p_audit_immutable_guard();