package p2p

import (
 "context"
 "errors"
 "time"

 "github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStore struct { pool *pgxpool.Pool }

func OpenPostgresStore(ctx context.Context, dsn string) (*PostgresStore, error) {
 pool, err := pgxpool.New(ctx, dsn)
 if err != nil { return nil, err }
 if err = pool.Ping(ctx); err != nil { pool.Close(); return nil, err }
 store := &PostgresStore{pool: pool}
 if err = store.Migrate(ctx); err != nil { pool.Close(); return nil, err }
 return store, nil
}
func (p *PostgresStore) Close() { p.pool.Close() }
func (p *PostgresStore) Migrate(ctx context.Context) error {
 _, err := p.pool.Exec(ctx, `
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
CREATE TABLE IF NOT EXISTS p2p_rate_limits (
 rate_key TEXT PRIMARY KEY,
 window_started_at TIMESTAMPTZ NOT NULL,
 request_count INTEGER NOT NULL CHECK (request_count > 0)
);
CREATE INDEX IF NOT EXISTS p2p_rate_limits_window_idx ON p2p_rate_limits(window_started_at);
`)
 return err
}
func (p *PostgresStore) Load(ctx context.Context) ([]deviceRecord, []*sessionRecord, error) {
 rows, err := p.pool.Query(ctx, `SELECT device_id,tenant_id,display_name,endpoint_type,created_at,token_hash FROM p2p_devices WHERE revoked_at IS NULL`)
 if err != nil { return nil,nil,err }
 devices := make([]deviceRecord,0)
 for rows.Next() {
  var d deviceRecord
  var endpoint string
  if err=rows.Scan(&d.Device.ID,&d.Device.TenantID,&d.Device.DisplayName,&endpoint,&d.Device.CreatedAt,&d.TokenHash); err != nil { rows.Close(); return nil,nil,err }
  d.Device.EndpointType=EndpointType(endpoint); devices=append(devices,d)
 }
 rows.Close(); if err=rows.Err(); err != nil { return nil,nil,err }
 sessionsRows,err:=p.pool.Query(ctx,`SELECT session_id,tenant_id,device_id,client_hash,expires_at FROM p2p_sessions WHERE expires_at > NOW()`)
 if err != nil { return nil,nil,err }
 sessions:=make([]*sessionRecord,0)
 for sessionsRows.Next() {
  s:=&sessionRecord{}
  if err=sessionsRows.Scan(&s.ID,&s.TenantID,&s.DeviceID,&s.ClientHash,&s.ExpiresAt); err != nil { sessionsRows.Close(); return nil,nil,err }
  sessions=append(sessions,s)
 }
 sessionsRows.Close(); if err=sessionsRows.Err(); err != nil { return nil,nil,err }
 return devices,sessions,nil
}
func (p *PostgresStore) SaveDevice(ctx context.Context, d deviceRecord) error {
 _,err:=p.pool.Exec(ctx,`INSERT INTO p2p_devices(device_id,tenant_id,display_name,endpoint_type,created_at,token_hash,revoked_at)
 VALUES($1,$2,$3,$4,$5,$6,NULL) ON CONFLICT(device_id) DO UPDATE SET tenant_id=EXCLUDED.tenant_id,display_name=EXCLUDED.display_name,endpoint_type=EXCLUDED.endpoint_type,token_hash=EXCLUDED.token_hash,revoked_at=NULL`,
 d.Device.ID,d.Device.TenantID,d.Device.DisplayName,string(d.Device.EndpointType),d.Device.CreatedAt,d.TokenHash)
 return err
}
func (p *PostgresStore) DeleteDeviceSessions(ctx context.Context,id string) error {
 _,err:=p.pool.Exec(ctx,`DELETE FROM p2p_sessions WHERE device_id=$1`,id); return err
}
func (p *PostgresStore) DeleteDevice(ctx context.Context,id string) error {
 _,err:=p.pool.Exec(ctx,`DELETE FROM p2p_devices WHERE device_id=$1`,id); return err
}
func (p *PostgresStore) SaveSession(ctx context.Context,s *sessionRecord) error {
 _,err:=p.pool.Exec(ctx,`INSERT INTO p2p_sessions(session_id,tenant_id,device_id,client_hash,expires_at)
 VALUES($1,$2,$3,$4,$5) ON CONFLICT(session_id) DO UPDATE SET client_hash=EXCLUDED.client_hash,expires_at=EXCLUDED.expires_at`,
 s.ID,s.TenantID,s.DeviceID,s.ClientHash,s.ExpiresAt)
 return err
}
func (p *PostgresStore) DeleteSession(ctx context.Context,id string) error {
 _,err:=p.pool.Exec(ctx,`DELETE FROM p2p_sessions WHERE session_id=$1`,id); return err
}
func (p *PostgresStore) DeleteExpiredSessions(ctx context.Context,now time.Time) error {
 _,err:=p.pool.Exec(ctx,`DELETE FROM p2p_sessions WHERE expires_at <= $1`,now); return err
}
var ErrStoreNotConfigured = errors.New("persistent store is not configured")

func (p *PostgresStore) RotateDevice(ctx context.Context, d deviceRecord) error {
 tx,err:=p.pool.Begin(ctx); if err!=nil{return err}; defer tx.Rollback(ctx)
 _,err=tx.Exec(ctx,`UPDATE p2p_devices SET token_hash=$2 WHERE device_id=$1 AND revoked_at IS NULL`,d.Device.ID,d.TokenHash)
 if err!=nil{return err}
 _,err=tx.Exec(ctx,`DELETE FROM p2p_sessions WHERE device_id=$1`,d.Device.ID); if err!=nil{return err}
 return tx.Commit(ctx)
}

func (p *PostgresStore) DeleteAllSessions(ctx context.Context) error {
	_, err := p.pool.Exec(ctx, `DELETE FROM p2p_sessions`)
	return err
}

func (p *PostgresStore) Ping(ctx context.Context) error {
	return p.pool.Ping(ctx)
}

 // AllowRate atomically enforces a fixed-window limit shared by all signaling
 // replicas using this PostgreSQL database.
 func (p *PostgresStore) AllowRate(ctx context.Context, key string, limit int, window time.Duration) (bool, error) {
  var count int
  err := p.pool.QueryRow(ctx, `
   INSERT INTO p2p_rate_limits(rate_key, window_started_at, request_count)
   VALUES($1, NOW(), 1)
   ON CONFLICT(rate_key) DO UPDATE SET
    window_started_at = CASE
     WHEN p2p_rate_limits.window_started_at <= NOW() - ($2 * INTERVAL '1 microsecond') THEN NOW()
     ELSE p2p_rate_limits.window_started_at
    END,
    request_count = CASE
     WHEN p2p_rate_limits.window_started_at <= NOW() - ($2 * INTERVAL '1 microsecond') THEN 1
     ELSE p2p_rate_limits.request_count + 1
    END
   RETURNING request_count
  `, key, window.Microseconds()).Scan(&count)
  if err != nil { return false, err }
  return count <= limit, nil
 }

 func (p *PostgresStore) DeleteOldRateLimits(ctx context.Context, olderThan time.Time) error {
  _, err := p.pool.Exec(ctx, `DELETE FROM p2p_rate_limits WHERE window_started_at < $1`, olderThan)
  return err
 }
