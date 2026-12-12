package p2p

import (
 "context"
 "os"
 "testing"
 "time"
)

func TestPostgresStoreIntegration(t *testing.T) {
 dsn:=os.Getenv("OXITA_P2P_TEST_DATABASE_URL")
 if dsn=="" { t.Skip("OXITA_P2P_TEST_DATABASE_URL is not configured") }
 ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second); defer cancel()
 store,err:=OpenPostgresStore(ctx,dsn); if err!=nil { t.Fatal(err) }; defer store.Close()
 id:="test-device-"+time.Now().Format("20060102150405.000000000")
 d:=deviceRecord{Device:Device{ID:id,TenantID:"test-tenant",DisplayName:"Integration camera",EndpointType:EndpointCamera,CreatedAt:time.Now().UTC()},TokenHash:hashToken("integration-secret")}
 if err=store.SaveDevice(ctx,d,1); err!=nil { t.Fatal(err) }
 defer store.DeleteDevice(context.Background(),id)
 // A tenant may create one device and one active session under this test quota.
 other:=d; other.Device.ID=id+"-over-quota"
 if err=store.SaveDevice(ctx,other,1); err!=ErrTenantQuotaExceeded { t.Fatalf("device quota error=%v, want ErrTenantQuotaExceeded",err) }
 s:=&sessionRecord{ID:id+"-session",TenantID:d.Device.TenantID,DeviceID:id,ClientHash:hashToken("client-secret"),ExpiresAt:time.Now().Add(time.Minute)}
 if err=store.SaveSession(ctx,s,1,"test-instance"); err!=nil { t.Fatal(err) }
 extraSession:=&sessionRecord{ID:id+"-session-over",TenantID:d.Device.TenantID,DeviceID:id,ClientHash:hashToken("other-client"),ExpiresAt:time.Now().Add(time.Minute)}
 if err=store.SaveSession(ctx,extraSession,1,"test-instance"); err!=ErrTenantQuotaExceeded { t.Fatalf("session quota error=%v, want ErrTenantQuotaExceeded",err) }
 if err=store.WriteAudit(ctx,AuditEvent{Action:"test.audit",ActorKind:"test",TenantID:d.Device.TenantID,DeviceID:id,Metadata:[]byte(`{"source":"integration-test"}`)}); err!=nil { t.Fatal(err) }
 var auditCount int
 if err=store.pool.QueryRow(ctx,`SELECT COUNT(*) FROM p2p_audit_events WHERE action='test.audit' AND device_id=$1`,id).Scan(&auditCount); err!=nil { t.Fatal(err) }
 if auditCount!=1 { t.Fatalf("audit event count=%d, want 1",auditCount) }
 allowed,err:=store.AllowRate(ctx,id+"-rate",1,time.Minute); if err!=nil { t.Fatal(err) }
 if !allowed { t.Fatal("first shared rate-limit request should be allowed") }
 allowed,err=store.AllowRate(ctx,id+"-rate",1,time.Minute); if err!=nil { t.Fatal(err) }
 if allowed { t.Fatal("second shared rate-limit request should be rejected") }
 devices,sessions,err:=store.Load(ctx); if err!=nil { t.Fatal(err) }
 foundDevice,foundSession:=false,false
 for _,got:=range devices { if got.Device.ID==id { foundDevice=got.TokenHash==d.TokenHash } }
 for _,got:=range sessions { if got.ID==s.ID { foundSession=got.ClientHash==s.ClientHash } }
 if !foundDevice||!foundSession { t.Fatalf("persistence roundtrip failed: device=%v session=%v",foundDevice,foundSession) }
 rotated:=d; rotated.TokenHash=hashToken("rotated-secret")
 if err=store.RotateDevice(ctx,rotated); err!=nil { t.Fatal(err) }
 devices,sessions,err=store.Load(ctx); if err!=nil { t.Fatal(err) }
 foundDevice,foundSession=false,false
 for _,got:=range devices { if got.Device.ID==id { foundDevice=got.TokenHash==rotated.TokenHash } }
 for _,got:=range sessions { if got.ID==s.ID { foundSession=true } }
 if !foundDevice||foundSession { t.Fatalf("rotation should persist new token and invalidate sessions: device=%v staleSession=%v",foundDevice,foundSession) }
 // A signaling process restart has no surviving WebSocket peers or pending
 // messages, so previously active sessions must not be resurrected.
 if err=store.SaveSession(ctx,s,1,"test-instance"); err!=nil { t.Fatal(err) }
 if err=store.DeleteAllSessions(ctx); err!=nil { t.Fatal(err) }
 _,sessions,err=store.Load(ctx); if err!=nil { t.Fatal(err) }
 for _,got:=range sessions { if got.ID==s.ID { t.Fatal("stale session survived DeleteAllSessions") } }
 if err=store.DeleteDevice(ctx,id); err!=nil { t.Fatal(err) }
}
