package p2p

import (
 "context"
 "os"
 "testing"
 "sync"
 "time"
)

func TestPostgresStoreIntegration(t *testing.T) {
 dsn:=os.Getenv("OXITA_P2P_TEST_DATABASE_URL")
 if dsn=="" { t.Skip("OXITA_P2P_TEST_DATABASE_URL is not configured") }
 ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second); defer cancel()
 store,err:=OpenPostgresStore(ctx,dsn); if err!=nil { t.Fatal(err) }; defer store.Close()
 if err=store.SetTenantQuota(ctx,"test-tenant",1,1);err!=nil{t.Fatal(err)}
 id:="test-device-"+time.Now().Format("20060102150405.000000000")
 d:=deviceRecord{Device:Device{ID:id,TenantID:"test-tenant",DisplayName:"Integration camera",EndpointType:EndpointCamera,CreatedAt:time.Now().UTC()},TokenHash:hashToken("integration-secret")}
 if err=store.SaveDevice(ctx,d,1); err!=nil { t.Fatal(err) }
 defer store.DeleteDevice(context.Background(),id)
 // A tenant may create one device and one active session under this test quota.
 other:=d; other.Device.ID=id+"-over-quota"
 if err=store.SaveDevice(ctx,other,1); err!=ErrTenantQuotaExceeded { t.Fatalf("device quota error=%v, want ErrTenantQuotaExceeded",err) }
 ownerInstance:="owner-"+id;viewerInstance:="viewer-"+id;deviceInstance:="device-"+id
 s:=&sessionRecord{ID:id+"-session",TenantID:d.Device.TenantID,DeviceID:id,ClientHash:hashToken("client-secret"),ExpiresAt:time.Now().Add(time.Minute)}
 if err=store.SaveSession(ctx,s,1,ownerInstance); err!=nil { t.Fatal(err) }
 // A viewer may connect to a different signaling replica than the session creator.
 if err=store.EnqueueSignal(ctx,ownerInstance,"client",s.ID,s.ID,SignalMessage{Type:"session.offer",SessionID:s.ID});err!=nil{t.Fatal(err)}
 attached,err:=store.AttachSessionClient(ctx,s.ID,viewerInstance,"viewer-connection",30*time.Second);if err!=nil||!attached{t.Fatalf("viewer attach=%v err=%v",attached,err)}
 route,err:=store.GetSessionRoute(ctx,s.ID);if err!=nil||route.ClientInstanceID!=viewerInstance{t.Fatalf("viewer route=%#v err=%v",route,err)}
 ownerQueue,err:=store.ClaimSignals(ctx,ownerInstance,10,5*time.Second);if err!=nil||len(ownerQueue)!=0{t.Fatalf("owner queue should have moved to viewer: %#v err=%v",ownerQueue,err)}
 viewerQueue,err:=store.ClaimSignals(ctx,viewerInstance,10,5*time.Second);if err!=nil||len(viewerQueue)!=1{t.Fatalf("viewer queue=%#v err=%v",viewerQueue,err)}
 if err=store.AckSignal(ctx,viewerQueue[0].ID);err!=nil{t.Fatal(err)}
 if err=store.ClearSessionClient(ctx,s.ID,viewerInstance,"viewer-connection",ownerInstance);err!=nil{t.Fatal(err)}
 extraSession:=&sessionRecord{ID:id+"-session-over",TenantID:d.Device.TenantID,DeviceID:id,ClientHash:hashToken("other-client"),ExpiresAt:time.Now().Add(time.Minute)}
 if err=store.SaveSession(ctx,extraSession,1,ownerInstance); err!=ErrTenantQuotaExceeded { t.Fatalf("session quota error=%v, want ErrTenantQuotaExceeded",err) }
 // Presence leases are connection-specific: stale disconnects must not erase
 // a replacement connection registered by another instance.
 connectionID:="connection-a"
 if err=store.RegisterPresence(ctx,id,"instance-a-"+id,connectionID,30*time.Second); err!=nil { t.Fatal(err) }
 presence,err:=store.LookupPresence(ctx,id); if err!=nil || presence.InstanceID!="instance-a-"+id { t.Fatalf("presence=%#v err=%v",presence,err) }
 if err=store.RegisterPresence(ctx,id,deviceInstance,"connection-b",30*time.Second); err!=nil { t.Fatal(err) }
 if err=store.RemovePresence(ctx,id,"instance-a-"+id,connectionID); err!=nil { t.Fatal(err) }
 presence,err=store.LookupPresence(ctx,id); if err!=nil || presence.InstanceID!=deviceInstance || presence.ConnectionID!="connection-b" { t.Fatalf("stale disconnect removed replacement presence: %#v err=%v",presence,err) }
 refreshed,err:=store.RefreshPresence(ctx,id,deviceInstance,"connection-b",30*time.Second); if err!=nil || !refreshed { t.Fatalf("presence refresh=%v err=%v",refreshed,err) }
 if err=store.EnqueueSignal(ctx,deviceInstance,"device",id,s.ID,SignalMessage{Type:"session.request",SessionID:s.ID}); err!=nil { t.Fatal(err) }
 queued,err:=store.ClaimSignals(ctx,deviceInstance,10,5*time.Second); if err!=nil || len(queued)!=1 || queued[0].Message.Type!="session.request" { t.Fatalf("queued=%#v err=%v",queued,err) }
 if err=store.AckSignal(ctx,queued[0].ID); err!=nil { t.Fatal(err) }
 if err=store.WriteAudit(ctx,AuditEvent{Action:"test.audit",ActorKind:"test",TenantID:d.Device.TenantID,DeviceID:id,Metadata:[]byte(`{"source":"integration-test"}`)}); err!=nil { t.Fatal(err) }
 var auditCount int
 if err=store.pool.QueryRow(ctx,`SELECT COUNT(*) FROM p2p_audit_events WHERE action='test.audit' AND device_id=$1`,id).Scan(&auditCount); err!=nil { t.Fatal(err) }
 if auditCount!=1 { t.Fatalf("manual audit event count=%d, want 1",auditCount) }
 var hashedCount int
 if err=store.pool.QueryRow(ctx,`SELECT COUNT(*) FROM p2p_audit_events WHERE device_id=$1 AND event_hash IS NOT NULL`,id).Scan(&hashedCount);err!=nil{t.Fatal(err)}
 if hashedCount<3 { t.Fatalf("hash-chained audit rows=%d, expected at least 3",hashedCount) }
 // Override the default tenant caps and verify the per-customer quota is used.
 if err=store.SetTenantQuota(ctx,d.Device.TenantID,2,2);err!=nil{t.Fatal(err)}
 if err=store.SaveDevice(ctx,other,1);err!=nil{t.Fatalf("tenant device override not applied: %v",err)}
 defer store.DeleteDevice(context.Background(),other.Device.ID)
 third:=d;third.Device.ID=id+"-third"
 if err=store.SaveDevice(ctx,third,1);err!=ErrTenantQuotaExceeded{t.Fatalf("tenant device quota error=%v, want ErrTenantQuotaExceeded",err)}
 if err=store.SaveSession(ctx,extraSession,1,"test-instance");err!=nil{t.Fatalf("tenant session override not applied: %v",err)}
 usage,err:=store.TenantUsage(ctx,d.Device.TenantID,1000,100);if err!=nil{t.Fatal(err)}
 if usage.Devices!=2 || usage.ActiveSessions!=2 || usage.DeviceLimit!=2 || usage.SessionLimit!=2 { t.Fatalf("tenant usage mismatch: %#v",usage) }
 exported,err:=store.ListAuditEvents(ctx,d.Device.TenantID,0,100);if err!=nil{t.Fatal(err)}
 if len(exported)<3 || exported[0].EventHash=="" { t.Fatalf("audit export missing events/hash chain: %#v",exported) }
 verified,err:=store.VerifyAuditChain(ctx,d.Device.TenantID);if err!=nil || !verified.Verified || verified.Events<3 { t.Fatalf("audit chain verification=%#v err=%v",verified,err) }
 if _,err=store.pool.Exec(ctx,`UPDATE p2p_audit_events SET action='tampered' WHERE event_id=$1`,exported[0].ID);err==nil { t.Fatal("append-only audit trigger allowed event mutation") }
 if _,err=store.PruneAuditBefore(ctx,time.Now().Add(time.Hour));err!=nil { t.Fatalf("audit retention prune failed: %v",err) }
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
 if err=store.SaveSession(ctx,s,1,ownerInstance); err!=nil { t.Fatal(err) }
 if err=store.DeleteAllSessions(ctx); err!=nil { t.Fatal(err) }
 _,sessions,err=store.Load(ctx); if err!=nil { t.Fatal(err) }
 for _,got:=range sessions { if got.ID==s.ID { t.Fatal("stale session survived DeleteAllSessions") } }
 if err=store.DeleteDevice(ctx,id); err!=nil { t.Fatal(err) }
}

func TestPostgresSignalQueueConcurrentClaims(t *testing.T) {
 dsn:=os.Getenv("OXITA_P2P_TEST_DATABASE_URL");if dsn==""{t.Skip("OXITA_P2P_TEST_DATABASE_URL is not configured")}
 ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second);defer cancel()
 store,err:=OpenPostgresStore(ctx,dsn);if err!=nil{t.Fatal(err)};defer store.Close()
 instance:="queue-stress-"+time.Now().Format("150405.000000000")
 const total=200
 // A worker crash is simulated by allowing a claim lease to expire without ack.
 retryInstance:=instance+"-retry"
 if err=store.EnqueueSignal(ctx,retryInstance,"device","retry-device","retry-session",SignalMessage{Type:"session.request",SessionID:"retry-session"});err!=nil{t.Fatal(err)}
 first,err:=store.ClaimSignals(ctx,retryInstance,1,20*time.Millisecond);if err!=nil||len(first)!=1{t.Fatalf("initial claim=%#v err=%v",first,err)}
 time.Sleep(30*time.Millisecond)
 retried,err:=store.ClaimSignals(ctx,retryInstance,1,time.Second);if err!=nil||len(retried)!=1||retried[0].ID!=first[0].ID{t.Fatalf("expired claim was not retried: first=%#v retry=%#v err=%v",first,retried,err)}
 if err=store.AckSignal(ctx,retried[0].ID);err!=nil{t.Fatal(err)}
 for i:=0;i<total;i++ { if err=store.EnqueueSignal(ctx,instance,"device","stress-device","stress-session",SignalMessage{Type:"session.ice_candidate",SessionID:"stress-session",Payload:map[string]int{"n":i}});err!=nil{t.Fatal(err)} }
 ids:=make(chan int64,total);var wg sync.WaitGroup
 for worker:=0;worker<4;worker++ { wg.Add(1);go func(){defer wg.Done();for { batch,claimErr:=store.ClaimSignals(ctx,instance,16,5*time.Second);if claimErr!=nil{t.Error(claimErr);return};if len(batch)==0{return};for _,item:=range batch{ids<-item.ID;if ackErr:=store.AckSignal(ctx,item.ID);ackErr!=nil{t.Error(ackErr);return}} }}() }
 wg.Wait();close(ids);seen:=map[int64]bool{};for id:=range ids{if seen[id]{t.Fatalf("duplicate message claim %d",id)};seen[id]=true}
 if len(seen)!=total{t.Fatalf("claimed %d/%d messages",len(seen),total)}
}
