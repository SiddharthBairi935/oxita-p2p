package p2p

import (
 "context"
 "encoding/json"
 "errors"
 "time"

 "github.com/jackc/pgx/v5"
)

var ErrPresenceNotFound = errors.New("device has no live presence")

type DevicePresence struct {
 InstanceID string
 ConnectionID string
 LeaseUntil time.Time
}

type SessionRoute struct {
 TenantID string
 DeviceID string
 OwnerInstanceID string
 ClientInstanceID string
 ExpiresAt time.Time
}

type ClusterSignal struct {
 ID int64
 TargetKind string
 TargetID string
 SessionID string
 Message SignalMessage
}

// RegisterPresence uses a connection-specific lease so a stale socket cannot
// remove a replacement connection's presence after reconnect.
func (p *PostgresStore) RegisterPresence(ctx context.Context, deviceID, instanceID, connectionID string, lease time.Duration) error {
 _,err:=p.pool.Exec(ctx,`INSERT INTO p2p_device_presence(device_id,instance_id,connection_id,lease_until)
 VALUES($1,$2,$3,NOW()+($4 * INTERVAL '1 microsecond'))
 ON CONFLICT(device_id) DO UPDATE SET instance_id=EXCLUDED.instance_id,connection_id=EXCLUDED.connection_id,lease_until=EXCLUDED.lease_until`,
 deviceID,instanceID,connectionID,lease.Microseconds())
 return err
}
func (p *PostgresStore) RefreshPresence(ctx context.Context, deviceID, instanceID, connectionID string, lease time.Duration) (bool,error) {
 tag,err:=p.pool.Exec(ctx,`UPDATE p2p_device_presence SET lease_until=NOW()+($4 * INTERVAL '1 microsecond')
 WHERE device_id=$1 AND instance_id=$2 AND connection_id=$3`,deviceID,instanceID,connectionID,lease.Microseconds())
 return tag.RowsAffected()==1,err
}
func (p *PostgresStore) RemovePresence(ctx context.Context, deviceID, instanceID, connectionID string) error {
 _,err:=p.pool.Exec(ctx,`DELETE FROM p2p_device_presence WHERE device_id=$1 AND instance_id=$2 AND connection_id=$3`,deviceID,instanceID,connectionID)
 return err
}
func (p *PostgresStore) LookupPresence(ctx context.Context, deviceID string) (DevicePresence,error) {
 var presence DevicePresence
 err:=p.pool.QueryRow(ctx,`SELECT instance_id,connection_id,lease_until FROM p2p_device_presence WHERE device_id=$1 AND lease_until>NOW()`,deviceID).Scan(&presence.InstanceID,&presence.ConnectionID,&presence.LeaseUntil)
 if errors.Is(err,pgx.ErrNoRows){return DevicePresence{},ErrPresenceNotFound}
 return presence,err
}
func (p *PostgresStore) GetSessionRoute(ctx context.Context, sessionID string) (SessionRoute,error) {
 var route SessionRoute
 err:=p.pool.QueryRow(ctx,`SELECT tenant_id,device_id,owner_instance_id,CASE WHEN client_lease_until>NOW() THEN COALESCE(client_instance_id,'') ELSE '' END,expires_at FROM p2p_sessions WHERE session_id=$1 AND expires_at>NOW()`,sessionID).Scan(&route.TenantID,&route.DeviceID,&route.OwnerInstanceID,&route.ClientInstanceID,&route.ExpiresAt)
 return route,err
}
type DeviceSessionRoute struct { SessionID string; OwnerInstanceID string; ClientInstanceID string }
func (p *PostgresStore) SessionsForDevice(ctx context.Context,deviceID string)([]DeviceSessionRoute,error){
 rows,err:=p.pool.Query(ctx,`SELECT session_id,owner_instance_id,COALESCE(client_instance_id,'') FROM p2p_sessions WHERE device_id=$1 AND expires_at>NOW()`,deviceID)
 if err!=nil{return nil,err}; defer rows.Close()
 result:=make([]DeviceSessionRoute,0)
 for rows.Next(){var item DeviceSessionRoute;if err=rows.Scan(&item.SessionID,&item.OwnerInstanceID,&item.ClientInstanceID);err!=nil{return nil,err};result=append(result,item)}
 return result,rows.Err()
}
func (p *PostgresStore) EnqueueSignal(ctx context.Context,targetInstance,targetKind,targetID,sessionID string,message SignalMessage) error {
 payload,err:=json.Marshal(message); if err!=nil{return err}
 _,err=p.pool.Exec(ctx,`INSERT INTO p2p_signal_queue(target_instance_id,target_kind,target_id,session_id,payload,expires_at)
 VALUES($1,$2,$3,$4,$5::jsonb,NOW()+INTERVAL '2 minutes')`,targetInstance,targetKind,targetID,sessionID,string(payload))
 return err
}
func (p *PostgresStore) ClaimSignals(ctx context.Context,instanceID string,limit int,lease time.Duration)([]ClusterSignal,error){
 rows,err:=p.pool.Query(ctx,`
 WITH picked AS (
  SELECT message_id FROM p2p_signal_queue
  WHERE target_instance_id=$1 AND expires_at>NOW()
   AND (claimed_until IS NULL OR claimed_until<NOW())
  ORDER BY message_id
  LIMIT $2 FOR UPDATE SKIP LOCKED
 )
 UPDATE p2p_signal_queue q SET claimed_until=NOW()+($3 * INTERVAL '1 microsecond'),attempts=attempts+1
 FROM picked WHERE q.message_id=picked.message_id
 RETURNING q.message_id,q.target_kind,q.target_id,q.session_id,q.payload`,
 instanceID,limit,lease.Microseconds())
 if err!=nil{return nil,err}
 defer rows.Close()
 result:=make([]ClusterSignal,0)
 for rows.Next(){
  var item ClusterSignal; var payload []byte
  if err=rows.Scan(&item.ID,&item.TargetKind,&item.TargetID,&item.SessionID,&payload);err!=nil{return nil,err}
  if err=json.Unmarshal(payload,&item.Message);err!=nil{return nil,err}
  result=append(result,item)
 }
 return result,rows.Err()
}
func (p *PostgresStore) AckSignal(ctx context.Context,id int64) error {
 _,err:=p.pool.Exec(ctx,`DELETE FROM p2p_signal_queue WHERE message_id=$1`,id);return err
}
func (p *PostgresStore) CleanupClusterState(ctx context.Context) error {
 _,err:=p.pool.Exec(ctx,`DELETE FROM p2p_device_presence WHERE lease_until<NOW()-INTERVAL '2 minutes';
 DELETE FROM p2p_signal_queue WHERE expires_at<NOW() OR (claimed_until<NOW()-INTERVAL '5 minutes' AND attempts>20);`)
 return err
}

func(p *PostgresStore) GetSession(ctx context.Context,id string)(*sessionRecord,error){
 s:=&sessionRecord{}
 err:=p.pool.QueryRow(ctx,`SELECT session_id,tenant_id,device_id,client_hash,expires_at,owner_instance_id FROM p2p_sessions WHERE session_id=$1 AND expires_at>NOW()`,id).Scan(&s.ID,&s.TenantID,&s.DeviceID,&s.ClientHash,&s.ExpiresAt,&s.OwnerInstanceID)
 if err!=nil{return nil,err};return s,nil
}
var ErrSessionUnauthorized=errors.New("invalid session client token")
func(p *PostgresStore) GetSessionForClient(ctx context.Context,id,clientHash string)(*sessionRecord,error){
 s,err:=p.GetSession(ctx,id);if err!=nil{return nil,err};if !secureEqual(s.ClientHash,clientHash){return nil,ErrSessionUnauthorized};return s,nil
}
func(p *PostgresStore) AttachSessionClient(ctx context.Context,id,instanceID,connectionID string,lease time.Duration)(bool,error){
 tx,err:=p.pool.Begin(ctx);if err!=nil{return false,err};defer tx.Rollback(ctx)
 tag,err:=tx.Exec(ctx,`UPDATE p2p_sessions SET client_instance_id=$2,client_connection_id=$3,client_lease_until=NOW()+($4 * INTERVAL '1 microsecond') WHERE session_id=$1 AND expires_at>NOW() AND (client_lease_until IS NULL OR client_lease_until<NOW() OR client_connection_id=$3)`,id,instanceID,connectionID,lease.Microseconds())
 if err!=nil{return false,err};if tag.RowsAffected()!=1{return false,nil}
 if _,err=tx.Exec(ctx,`UPDATE p2p_signal_queue SET target_instance_id=$2,claimed_until=NULL WHERE session_id=$1 AND target_kind='client' AND expires_at>NOW()`,id,instanceID);err!=nil{return false,err}
 if err=tx.Commit(ctx);err!=nil{return false,err};return true,nil
}
func(p *PostgresStore) RefreshSessionClient(ctx context.Context,id,instanceID,connectionID string,lease time.Duration)(bool,error){
 tag,err:=p.pool.Exec(ctx,`UPDATE p2p_sessions SET client_lease_until=NOW()+($4 * INTERVAL '1 microsecond') WHERE session_id=$1 AND client_instance_id=$2 AND client_connection_id=$3`,id,instanceID,connectionID,lease.Microseconds())
 return tag.RowsAffected()==1,err
}
func(p *PostgresStore) ClearSessionClient(ctx context.Context,id,instanceID,connectionID,ownerInstanceID string)error{
 tx,err:=p.pool.Begin(ctx);if err!=nil{return err};defer tx.Rollback(ctx)
 _,err=tx.Exec(ctx,`UPDATE p2p_sessions SET client_instance_id='',client_connection_id='',client_lease_until=NULL WHERE session_id=$1 AND client_instance_id=$2 AND client_connection_id=$3`,id,instanceID,connectionID);if err!=nil{return err}
 if ownerInstanceID!="" { if _,err=tx.Exec(ctx,`UPDATE p2p_signal_queue SET target_instance_id=$2,claimed_until=NULL WHERE session_id=$1 AND target_kind='client' AND expires_at>NOW()`,id,ownerInstanceID);err!=nil{return err} }
 return tx.Commit(ctx)
}
func enqueueSignalTx(ctx context.Context,tx pgx.Tx,targetInstance,targetKind,targetID,sessionID string,message SignalMessage)error{
 payload,err:=json.Marshal(message);if err!=nil{return err}
 _,err=tx.Exec(ctx,`INSERT INTO p2p_signal_queue(target_instance_id,target_kind,target_id,session_id,payload,expires_at)
 VALUES($1,$2,$3,$4,$5::jsonb,NOW()+INTERVAL '2 minutes')`,targetInstance,targetKind,targetID,sessionID,string(payload))
 return err
}
