package p2p

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "time"

 "github.com/jackc/pgx/v5"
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
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 owner_instance_id TEXT NOT NULL DEFAULT '',
 client_instance_id TEXT NOT NULL DEFAULT '',
 client_connection_id TEXT NOT NULL DEFAULT '',
 client_lease_until TIMESTAMPTZ
);
ALTER TABLE p2p_sessions ADD COLUMN IF NOT EXISTS owner_instance_id TEXT NOT NULL DEFAULT '';
ALTER TABLE p2p_sessions ADD COLUMN IF NOT EXISTS client_instance_id TEXT NOT NULL DEFAULT '';
ALTER TABLE p2p_sessions ADD COLUMN IF NOT EXISTS client_connection_id TEXT NOT NULL DEFAULT '';
ALTER TABLE p2p_sessions ADD COLUMN IF NOT EXISTS client_lease_until TIMESTAMPTZ;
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
 occurred_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS p2p_audit_tenant_time_idx ON p2p_audit_events(tenant_id, occurred_at DESC);
CREATE INDEX IF NOT EXISTS p2p_audit_device_time_idx ON p2p_audit_events(device_id, occurred_at DESC);
ALTER TABLE p2p_audit_events ADD COLUMN IF NOT EXISTS previous_hash BYTEA;
ALTER TABLE p2p_audit_events ADD COLUMN IF NOT EXISTS event_hash BYTEA;
CREATE OR REPLACE FUNCTION p2p_audit_immutable_guard() RETURNS trigger AS $p2p$
BEGIN
 IF TG_OP='DELETE' AND current_setting('oxita.audit_maintenance',true)='on' THEN RETURN OLD; END IF;
 RAISE EXCEPTION 'p2p audit events are append-only';
END;
$p2p$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS p2p_audit_immutable ON p2p_audit_events;
CREATE TRIGGER p2p_audit_immutable BEFORE UPDATE OR DELETE ON p2p_audit_events
 FOR EACH ROW EXECUTE FUNCTION p2p_audit_immutable_guard();
CREATE TABLE IF NOT EXISTS p2p_device_presence (
 device_id TEXT PRIMARY KEY REFERENCES p2p_devices(device_id) ON DELETE CASCADE,
 instance_id TEXT NOT NULL,
 connection_id TEXT NOT NULL,
 lease_until TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS p2p_device_presence_lease_idx ON p2p_device_presence(lease_until);
CREATE TABLE IF NOT EXISTS p2p_signal_queue (
 message_id BIGSERIAL PRIMARY KEY,
 target_instance_id TEXT NOT NULL,
 target_kind TEXT NOT NULL CHECK (target_kind IN ('device','client')),
 target_id TEXT NOT NULL,
 session_id TEXT NOT NULL,
 payload JSONB NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 expires_at TIMESTAMPTZ NOT NULL,
 claimed_until TIMESTAMPTZ,
 attempts INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS p2p_signal_queue_delivery_idx ON p2p_signal_queue(target_instance_id,claimed_until,message_id);
CREATE TABLE IF NOT EXISTS p2p_tenant_quotas (
 tenant_id TEXT PRIMARY KEY,
 device_limit INTEGER NOT NULL CHECK (device_limit BETWEEN 1 AND 1000000),
 session_limit INTEGER NOT NULL CHECK (session_limit BETWEEN 1 AND 1000000),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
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
func (p *PostgresStore) SaveDevice(ctx context.Context, d deviceRecord, tenantLimit int) error {
 tx, err := p.pool.Begin(ctx)
 if err != nil { return err }
 defer tx.Rollback(ctx)
 if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, d.Device.TenantID); err != nil { return err }
 var exists bool
 if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM p2p_devices WHERE device_id=$1 AND revoked_at IS NULL)`, d.Device.ID).Scan(&exists); err != nil { return err }
 effectiveLimit:=tenantLimit
 if err=tx.QueryRow(ctx,`SELECT device_limit FROM p2p_tenant_quotas WHERE tenant_id=$1`,d.Device.TenantID).Scan(&effectiveLimit); err!=nil && err!=pgx.ErrNoRows { return err } else if err==pgx.ErrNoRows { effectiveLimit=tenantLimit }
 if !exists && effectiveLimit > 0 {
  var count int
  if err = tx.QueryRow(ctx, `SELECT COUNT(*) FROM p2p_devices WHERE tenant_id=$1 AND revoked_at IS NULL`, d.Device.TenantID).Scan(&count); err != nil { return err }
  if count >= effectiveLimit { return ErrTenantQuotaExceeded }
 }
 _, err = tx.Exec(ctx, `INSERT INTO p2p_devices(device_id,tenant_id,display_name,endpoint_type,created_at,token_hash,revoked_at)
 VALUES($1,$2,$3,$4,$5,$6,NULL) ON CONFLICT(device_id) DO UPDATE SET tenant_id=EXCLUDED.tenant_id,display_name=EXCLUDED.display_name,endpoint_type=EXCLUDED.endpoint_type,token_hash=EXCLUDED.token_hash,revoked_at=NULL`,
 d.Device.ID,d.Device.TenantID,d.Device.DisplayName,string(d.Device.EndpointType),d.Device.CreatedAt,d.TokenHash)
 if err != nil { return err }
 if err=appendAuditTx(ctx,tx,AuditEvent{Action:"device.enrolled",ActorKind:"provisioner",TenantID:d.Device.TenantID,DeviceID:d.Device.ID});err!=nil{return err}
 return tx.Commit(ctx)
}
func (p *PostgresStore) DeleteDeviceSessions(ctx context.Context,id string) error {
 _,err:=p.pool.Exec(ctx,`DELETE FROM p2p_sessions WHERE device_id=$1`,id); return err
}

func queueSessionTerminationTx(ctx context.Context,tx pgx.Tx,sessionID,deviceID,ownerInstance,clientInstance string)error{
 msg:=SignalMessage{Type:"session.close",SessionID:sessionID,Payload:map[string]string{"reason":"session terminated"}}
 var deviceInstance string
 err:=tx.QueryRow(ctx,`SELECT instance_id FROM p2p_device_presence WHERE device_id=$1 AND lease_until>NOW()`,deviceID).Scan(&deviceInstance)
 if err!=nil && err!=pgx.ErrNoRows{return err}
 if deviceInstance!="" { if err=enqueueSignalTx(ctx,tx,deviceInstance,"device",deviceID,sessionID,msg);err!=nil{return err} }
 targetClient:=clientInstance;if targetClient==""{targetClient=ownerInstance}
 if targetClient!="" { if err=enqueueSignalTx(ctx,tx,targetClient,"client",sessionID,sessionID,msg);err!=nil{return err} }
 return nil
}

func (p *PostgresStore) DeleteDevice(ctx context.Context,id string) error {
 tx,err:=p.pool.Begin(ctx);if err!=nil{return err};defer tx.Rollback(ctx)
 var tenantID string
 _=tx.QueryRow(ctx,`SELECT tenant_id FROM p2p_devices WHERE device_id=$1`,id).Scan(&tenantID)
 rows,err:=tx.Query(ctx,`SELECT session_id,owner_instance_id,CASE WHEN client_lease_until>NOW() THEN client_instance_id ELSE '' END FROM p2p_sessions WHERE device_id=$1 FOR UPDATE`,id);if err!=nil{return err}
 type closing struct{id,owner,client string};items:=make([]closing,0)
 for rows.Next(){var item closing;if err=rows.Scan(&item.id,&item.owner,&item.client);err!=nil{rows.Close();return err};items=append(items,item)}
 rows.Close();if err=rows.Err();err!=nil{return err}
 for _,item:=range items{if err=queueSessionTerminationTx(ctx,tx,item.id,id,item.owner,item.client);err!=nil{return err};if err=appendAuditTx(ctx,tx,AuditEvent{Action:"session.closed",ActorKind:"provisioner",TenantID:tenantID,DeviceID:id,SessionID:item.id});err!=nil{return err}}
 if _,err=tx.Exec(ctx,`DELETE FROM p2p_devices WHERE device_id=$1`,id);err!=nil{return err}
 if tenantID!="" { if err=appendAuditTx(ctx,tx,AuditEvent{Action:"device.revoked",ActorKind:"provisioner",TenantID:tenantID,DeviceID:id});err!=nil{return err} }
 return tx.Commit(ctx)
}
func (p *PostgresStore) SaveSession(ctx context.Context,s *sessionRecord, tenantLimit int, ownerInstanceID string) error {
 tx, err := p.pool.Begin(ctx)
 if err != nil { return err }
 defer tx.Rollback(ctx)
 if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, s.TenantID); err != nil { return err }
 var exists bool
 if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM p2p_sessions WHERE session_id=$1)`, s.ID).Scan(&exists); err != nil { return err }
 effectiveLimit:=tenantLimit
 if err=tx.QueryRow(ctx,`SELECT session_limit FROM p2p_tenant_quotas WHERE tenant_id=$1`,s.TenantID).Scan(&effectiveLimit); err!=nil && err!=pgx.ErrNoRows { return err } else if err==pgx.ErrNoRows { effectiveLimit=tenantLimit }
 if !exists && effectiveLimit > 0 {
  var count int
  if err = tx.QueryRow(ctx, `SELECT COUNT(*) FROM p2p_sessions WHERE tenant_id=$1 AND expires_at > NOW()`, s.TenantID).Scan(&count); err != nil { return err }
  if count >= effectiveLimit { return ErrTenantQuotaExceeded }
 }
 _, err = tx.Exec(ctx, `INSERT INTO p2p_sessions(session_id,tenant_id,device_id,client_hash,expires_at,owner_instance_id)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(session_id) DO UPDATE SET client_hash=EXCLUDED.client_hash,expires_at=EXCLUDED.expires_at,owner_instance_id=EXCLUDED.owner_instance_id`,
 s.ID,s.TenantID,s.DeviceID,s.ClientHash,s.ExpiresAt,ownerInstanceID)
 if err != nil { return err }
 if err=appendAuditTx(ctx,tx,AuditEvent{Action:"session.created",ActorKind:"vms",TenantID:s.TenantID,DeviceID:s.DeviceID,SessionID:s.ID});err!=nil{return err}
 return tx.Commit(ctx)
}
func (p *PostgresStore) DeleteSession(ctx context.Context,id string) error {
 tx,err:=p.pool.Begin(ctx);if err!=nil{return err};defer tx.Rollback(ctx)
 var tenantID,deviceID string
 scanErr:=tx.QueryRow(ctx,`SELECT tenant_id,device_id FROM p2p_sessions WHERE session_id=$1`,id).Scan(&tenantID,&deviceID)
 if scanErr!=nil && scanErr!=pgx.ErrNoRows{return scanErr}
 if _,err=tx.Exec(ctx,`DELETE FROM p2p_sessions WHERE session_id=$1`,id);err!=nil{return err}
 if scanErr==nil { if err=appendAuditTx(ctx,tx,AuditEvent{Action:"session.closed",ActorKind:"system",TenantID:tenantID,DeviceID:deviceID,SessionID:id});err!=nil{return err} }
 return tx.Commit(ctx)
}
func (p *PostgresStore) DeleteExpiredSessions(ctx context.Context,now time.Time)error{
 tx,err:=p.pool.Begin(ctx);if err!=nil{return err};defer tx.Rollback(ctx)
 rows,err:=tx.Query(ctx,`SELECT session_id,tenant_id,device_id,owner_instance_id,CASE WHEN client_lease_until>NOW() THEN client_instance_id ELSE '' END FROM p2p_sessions WHERE expires_at<=$1 FOR UPDATE SKIP LOCKED`,now);if err!=nil{return err}
 type expired struct{id,tenant,device,owner,client string};items:=make([]expired,0)
 for rows.Next(){var item expired;if err=rows.Scan(&item.id,&item.tenant,&item.device,&item.owner,&item.client);err!=nil{rows.Close();return err};items=append(items,item)}
 rows.Close();if err=rows.Err();err!=nil{return err}
 for _,item:=range items {
  if err=queueSessionTerminationTx(ctx,tx,item.id,item.device,item.owner,item.client);err!=nil{return err}
  if err=appendAuditTx(ctx,tx,AuditEvent{Action:"session.expired",ActorKind:"system",TenantID:item.tenant,DeviceID:item.device,SessionID:item.id,OccurredAt:now});err!=nil{return err}
 }
 if _,err=tx.Exec(ctx,`DELETE FROM p2p_sessions WHERE expires_at<=$1`,now);err!=nil{return err}
 return tx.Commit(ctx)
}
var ErrStoreNotConfigured = errors.New("persistent store is not configured")
var ErrTenantQuotaExceeded = errors.New("tenant quota exceeded")

func (p *PostgresStore) RotateDevice(ctx context.Context,d deviceRecord)error{
 tx,err:=p.pool.Begin(ctx);if err!=nil{return err};defer tx.Rollback(ctx)
 rows,err:=tx.Query(ctx,`SELECT session_id,owner_instance_id,CASE WHEN client_lease_until>NOW() THEN client_instance_id ELSE '' END FROM p2p_sessions WHERE device_id=$1 FOR UPDATE`,d.Device.ID);if err!=nil{return err}
 type closing struct{id,owner,client string};items:=make([]closing,0)
 for rows.Next(){var item closing;if err=rows.Scan(&item.id,&item.owner,&item.client);err!=nil{rows.Close();return err};items=append(items,item)}
 rows.Close();if err=rows.Err();err!=nil{return err}
 for _,item:=range items{if err=queueSessionTerminationTx(ctx,tx,item.id,d.Device.ID,item.owner,item.client);err!=nil{return err};if err=appendAuditTx(ctx,tx,AuditEvent{Action:"session.closed",ActorKind:"device",TenantID:d.Device.TenantID,DeviceID:d.Device.ID,SessionID:item.id});err!=nil{return err}}
 if _,err=tx.Exec(ctx,`UPDATE p2p_devices SET token_hash=$2 WHERE device_id=$1 AND revoked_at IS NULL`,d.Device.ID,d.TokenHash);err!=nil{return err}
 if _,err=tx.Exec(ctx,`DELETE FROM p2p_sessions WHERE device_id=$1`,d.Device.ID);err!=nil{return err}
 if err=appendAuditTx(ctx,tx,AuditEvent{Action:"device.token_rotated",ActorKind:"device",TenantID:d.Device.TenantID,DeviceID:d.Device.ID});err!=nil{return err}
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

 
// WriteAudit persists security- and lifecycle-relevant events. Callers must never
// include bearer tokens, SDP, ICE candidates, RTSP URLs, or camera credentials.
func appendAuditTx(ctx context.Context,tx pgx.Tx,event AuditEvent) error {
 metadata:=event.Metadata
 if len(metadata)==0 { metadata=[]byte(`{}`) }
 if !json.Valid(metadata) { return errors.New("audit metadata must be valid JSON") }
 if event.OccurredAt.IsZero() { event.OccurredAt=time.Now().UTC() }; event.OccurredAt=event.OccurredAt.UTC().Truncate(time.Microsecond)
 var normalizedMetadata string
 if err:=tx.QueryRow(ctx,`SELECT $1::jsonb::text`,string(metadata)).Scan(&normalizedMetadata);err!=nil{return err}; metadata=[]byte(normalizedMetadata)
 if _,err:=tx.Exec(ctx,`SELECT pg_advisory_xact_lock(hashtext($1))` ,"oxita-p2p-audit-chain:"+event.TenantID);err!=nil{return err}
 var previous []byte
 err:=tx.QueryRow(ctx,`SELECT event_hash FROM p2p_audit_events WHERE tenant_id=$1 AND event_hash IS NOT NULL ORDER BY event_id DESC LIMIT 1`,event.TenantID).Scan(&previous)
 if err!=nil && err!=pgx.ErrNoRows{return err}
 canonical,err:=json.Marshal(struct{
  Action string `json:"action"`; ActorKind string `json:"actor_kind"`; ActorID string `json:"actor_id"`
  TenantID string `json:"tenant_id"`; DeviceID string `json:"device_id"`; SessionID string `json:"session_id"`
  Metadata json.RawMessage `json:"metadata"`; OccurredAt time.Time `json:"occurred_at"`
 }{event.Action,event.ActorKind,event.ActorID,event.TenantID,event.DeviceID,event.SessionID,json.RawMessage(metadata),event.OccurredAt})
 if err!=nil{return err}
 input:=make([]byte,0,len(previous)+len(canonical)); input=append(input,previous...); input=append(input,canonical...)
 sum:=sha256.Sum256(input)
 _,err=tx.Exec(ctx,`INSERT INTO p2p_audit_events(action,actor_kind,actor_id,tenant_id,device_id,session_id,metadata,occurred_at,previous_hash,event_hash)
 VALUES($1,$2,$3,$4,$5,$6,$7::jsonb,$8,$9,$10)`,
 event.Action,event.ActorKind,event.ActorID,event.TenantID,event.DeviceID,event.SessionID,string(metadata),event.OccurredAt,previous,sum[:])
 return err
}
func (p *PostgresStore) WriteAudit(ctx context.Context,event AuditEvent) error {
 tx,err:=p.pool.Begin(ctx);if err!=nil{return err};defer tx.Rollback(ctx)
 if err=appendAuditTx(ctx,tx,event);err!=nil{return err}
 return tx.Commit(ctx)
}
type AuditEventRecord struct {
 ID int64 `json:"id"`
 Action string `json:"action"`
 ActorKind string `json:"actor_kind"`
 ActorID string `json:"actor_id"`
 TenantID string `json:"tenant_id"`
 DeviceID string `json:"device_id"`
 SessionID string `json:"session_id"`
 Metadata json.RawMessage `json:"metadata"`
 OccurredAt time.Time `json:"occurred_at"`
 PreviousHash string `json:"previous_hash"`
 EventHash string `json:"event_hash"`
}
func(p *PostgresStore) ListAuditEvents(ctx context.Context,tenantID string,afterID int64,limit int)([]AuditEventRecord,error){
 rows,err:=p.pool.Query(ctx,`SELECT event_id,action,actor_kind,actor_id,tenant_id,device_id,session_id,metadata,occurred_at,previous_hash,event_hash
 FROM p2p_audit_events WHERE tenant_id=$1 AND event_id>$2 ORDER BY event_id LIMIT $3`,tenantID,afterID,limit)
 if err!=nil{return nil,err};defer rows.Close()
 result:=make([]AuditEventRecord,0)
 for rows.Next(){var item AuditEventRecord;var prev,hash []byte
  if err=rows.Scan(&item.ID,&item.Action,&item.ActorKind,&item.ActorID,&item.TenantID,&item.DeviceID,&item.SessionID,&item.Metadata,&item.OccurredAt,&prev,&hash);err!=nil{return nil,err}
  item.PreviousHash=hex.EncodeToString(prev);item.EventHash=hex.EncodeToString(hash);result=append(result,item)
 }
 return result,rows.Err()
}
func(p *PostgresStore) PruneAuditBefore(ctx context.Context,before time.Time)(int64,error){
 tx,err:=p.pool.Begin(ctx);if err!=nil{return 0,err};defer tx.Rollback(ctx)
 if _,err=tx.Exec(ctx,`SELECT set_config('oxita.audit_maintenance','on',true)`);err!=nil{return 0,err}
 tag,err:=tx.Exec(ctx,`DELETE FROM p2p_audit_events WHERE occurred_at<$1`,before);if err!=nil{return 0,err}
 if err=tx.Commit(ctx);err!=nil{return 0,err};return tag.RowsAffected(),nil
}

type TenantUsage struct {
 TenantID string `json:"tenant_id"`
 Devices int `json:"devices"`
 ActiveSessions int `json:"active_sessions"`
 DeviceLimit int `json:"device_limit"`
 SessionLimit int `json:"session_limit"`
}
func (p *PostgresStore) SetTenantQuota(ctx context.Context,tenantID string,deviceLimit,sessionLimit int) error {
 tx,err:=p.pool.Begin(ctx);if err!=nil{return err};defer tx.Rollback(ctx)
 if _,err=tx.Exec(ctx,`SELECT pg_advisory_xact_lock(hashtext($1))`,tenantID);err!=nil{return err}
 if _,err=tx.Exec(ctx,`INSERT INTO p2p_tenant_quotas(tenant_id,device_limit,session_limit,updated_at) VALUES($1,$2,$3,NOW())
 ON CONFLICT(tenant_id) DO UPDATE SET device_limit=EXCLUDED.device_limit,session_limit=EXCLUDED.session_limit,updated_at=NOW()`,tenantID,deviceLimit,sessionLimit);err!=nil{return err}
 return tx.Commit(ctx)
}
func (p *PostgresStore) TenantUsage(ctx context.Context,tenantID string,defaultDevices,defaultSessions int)(TenantUsage,error){
 usage:=TenantUsage{TenantID:tenantID,DeviceLimit:defaultDevices,SessionLimit:defaultSessions}
 err:=p.pool.QueryRow(ctx,`SELECT device_limit,session_limit FROM p2p_tenant_quotas WHERE tenant_id=$1`,tenantID).Scan(&usage.DeviceLimit,&usage.SessionLimit)
 if err!=nil && err!=pgx.ErrNoRows{return usage,err}
 err=p.pool.QueryRow(ctx,`SELECT COUNT(*) FILTER (WHERE revoked_at IS NULL) FROM p2p_devices WHERE tenant_id=$1`,tenantID).Scan(&usage.Devices)
 if err!=nil{return usage,err}
 err=p.pool.QueryRow(ctx,`SELECT COUNT(*) FROM p2p_sessions WHERE tenant_id=$1 AND expires_at>NOW()`,tenantID).Scan(&usage.ActiveSessions)
 return usage,err
}

type AuditVerification struct {
 TenantID string `json:"tenant_id"`
 Events int `json:"events"`
 FirstEventID int64 `json:"first_event_id"`
 LastEventID int64 `json:"last_event_id"`
 Verified bool `json:"verified"`
 FailureEventID int64 `json:"failure_event_id,omitempty"`
}
func(p *PostgresStore) VerifyAuditChain(ctx context.Context,tenantID string)(AuditVerification,error){
 result:=AuditVerification{TenantID:tenantID,Verified:true}
 rows,err:=p.pool.Query(ctx,`SELECT event_id,action,actor_kind,actor_id,tenant_id,device_id,session_id,metadata,occurred_at,previous_hash,event_hash
 FROM p2p_audit_events WHERE tenant_id=$1 AND event_hash IS NOT NULL ORDER BY event_id`,tenantID)
 if err!=nil{return result,err};defer rows.Close()
 var prior []byte
 for rows.Next(){
  var item AuditEventRecord;var previous,stored []byte
  if err=rows.Scan(&item.ID,&item.Action,&item.ActorKind,&item.ActorID,&item.TenantID,&item.DeviceID,&item.SessionID,&item.Metadata,&item.OccurredAt,&previous,&stored);err!=nil{return result,err}
  if result.Events==0 { prior=append([]byte(nil),previous...);result.FirstEventID=item.ID } else if !equalBytes(previous,prior) { result.Verified=false;result.FailureEventID=item.ID;return result,nil }
  canonical,marshalErr:=json.Marshal(struct{
   Action string `json:"action"`; ActorKind string `json:"actor_kind"`; ActorID string `json:"actor_id"`
   TenantID string `json:"tenant_id"`; DeviceID string `json:"device_id"`; SessionID string `json:"session_id"`
   Metadata json.RawMessage `json:"metadata"`; OccurredAt time.Time `json:"occurred_at"`
  }{item.Action,item.ActorKind,item.ActorID,item.TenantID,item.DeviceID,item.SessionID,item.Metadata,item.OccurredAt})
  if marshalErr!=nil{return result,marshalErr}
  input:=append(append([]byte(nil),previous...),canonical...);sum:=sha256.Sum256(input)
  if !equalBytes(sum[:],stored){result.Verified=false;result.FailureEventID=item.ID;return result,nil}
  prior=stored;result.LastEventID=item.ID;result.Events++
 }
 return result,rows.Err()
}
func equalBytes(a,b []byte)bool{if len(a)!=len(b){return false};var diff byte;for i:=range a{diff|=a[i]^b[i]};return diff==0}

type ClusterStats struct { OnlineDevices int64; ActiveSessions int64; PendingSignals int64 }
func(p *PostgresStore) ClusterStats(ctx context.Context)(ClusterStats,error){
 var result ClusterStats
 err:=p.pool.QueryRow(ctx,`SELECT COUNT(*) FROM p2p_device_presence WHERE lease_until>NOW()`).Scan(&result.OnlineDevices);if err!=nil{return result,err}
 err=p.pool.QueryRow(ctx,`SELECT COUNT(*) FROM p2p_sessions WHERE expires_at>NOW()`).Scan(&result.ActiveSessions);if err!=nil{return result,err}
 err=p.pool.QueryRow(ctx,`SELECT COUNT(*) FROM p2p_signal_queue WHERE expires_at>NOW()`).Scan(&result.PendingSignals)
 return result,err
}
