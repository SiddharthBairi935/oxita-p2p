package p2p

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)
func testServer()*Server{return &Server{enrollmentKey:"test-enrollment-secret",sessionKey:"test-session-signing-secret",devices:map[string]deviceRecord{},online:map[string]*peer{},sessions:map[string]*sessionRecord{}}}
func TestEnrollRequiresCredential(t *testing.T){
	s:=testServer();body:=[]byte(`{"tenant_id":"tenant-a","display_name":"Camera 1","endpoint_type":"camera"}`)
	req:=httptest.NewRequest(http.MethodPost,"/v1/devices/enroll",bytes.NewReader(body));rec:=httptest.NewRecorder();s.Handler().ServeHTTP(rec,req)
	if rec.Code!=http.StatusUnauthorized{t.Fatalf("status=%d",rec.Code)}
}
func TestEnrollCreatesDeviceAndReturnsTokenOnce(t *testing.T){
	s:=testServer();body:=[]byte(`{"tenant_id":"tenant-a","display_name":"Gateway 1","endpoint_type":"gateway"}`)
	req:=httptest.NewRequest(http.MethodPost,"/v1/devices/enroll",bytes.NewReader(body));req.Header.Set("Authorization","Bearer test-enrollment-secret")
	rec:=httptest.NewRecorder();s.Handler().ServeHTTP(rec,req)
	if rec.Code!=http.StatusCreated{t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String())}
	var result EnrollResponse;if err:=json.Unmarshal(rec.Body.Bytes(),&result);err!=nil{t.Fatal(err)}
	if result.Device.ID==""||result.Token==""{t.Fatalf("missing identity/token: %#v",result)}
	s.mu.RLock();stored:=s.devices[result.Device.ID];s.mu.RUnlock()
	if stored.TokenHash!=hashToken(result.Token){t.Fatal("device token was not stored as a hash")}
}
func TestEnrollRejectsUnknownEndpointType(t *testing.T){
	s:=testServer();body:=[]byte(`{"tenant_id":"tenant-a","display_name":"Unknown","endpoint_type":"unknown"}`)
	req:=httptest.NewRequest(http.MethodPost,"/v1/devices/enroll",bytes.NewReader(body));req.Header.Set("Authorization","Bearer test-enrollment-secret")
	rec:=httptest.NewRecorder();s.Handler().ServeHTTP(rec,req)
	if rec.Code!=http.StatusBadRequest{t.Fatalf("status=%d",rec.Code)}
}

func TestRotateDeviceTokenInvalidatesOldToken(t *testing.T){
	s:=testServer();body:=[]byte(`{"tenant_id":"tenant-a","display_name":"Camera","endpoint_type":"camera"}`)
	req:=httptest.NewRequest(http.MethodPost,"/v1/devices/enroll",bytes.NewReader(body));req.Header.Set("Authorization","Bearer test-enrollment-secret")
	rec:=httptest.NewRecorder();s.Handler().ServeHTTP(rec,req);var enrolled EnrollResponse
	if err:=json.Unmarshal(rec.Body.Bytes(),&enrolled);err!=nil{t.Fatal(err)}
	rotate:=httptest.NewRequest(http.MethodPost,"/v1/devices/"+enrolled.Device.ID+"/rotate-token",nil);rotate.SetPathValue("deviceID",enrolled.Device.ID);rotate.Header.Set("Authorization","Bearer "+enrolled.Token)
	rotated:=httptest.NewRecorder();s.Handler().ServeHTTP(rotated,rotate);if rotated.Code!=http.StatusOK{t.Fatalf("rotation status=%d body=%s",rotated.Code,rotated.Body.String())}
	var result map[string]string;if err:=json.Unmarshal(rotated.Body.Bytes(),&result);err!=nil{t.Fatal(err)}
	if result["device_token"]==""||result["device_token"]==enrolled.Token{t.Fatal("rotation did not issue a new token")}
	s.mu.RLock();stored:=s.devices[enrolled.Device.ID];s.mu.RUnlock()
	if stored.TokenHash!=hashToken(result["device_token"]){t.Fatal("new token hash not stored")}
}
func TestRevokeDeviceRequiresEnrollmentCredential(t *testing.T){
	s:=testServer();s.devices["device-1"]=deviceRecord{Device:Device{ID:"device-1"},TokenHash:hashToken("device-token")}
	req:=httptest.NewRequest(http.MethodDelete,"/v1/devices/device-1",nil);req.SetPathValue("deviceID","device-1")
	rec:=httptest.NewRecorder();s.Handler().ServeHTTP(rec,req);if rec.Code!=http.StatusUnauthorized{t.Fatalf("status=%d",rec.Code)}
}

func TestRevokeDeviceRemovesDeviceAndSessions(t *testing.T){
	s:=testServer();s.devices["device-1"]=deviceRecord{Device:Device{ID:"device-1"},TokenHash:hashToken("device-token")}
	s.sessions["session-1"]=&sessionRecord{ID:"session-1",DeviceID:"device-1"}
	req:=httptest.NewRequest(http.MethodDelete,"/v1/devices/device-1",nil);req.SetPathValue("deviceID","device-1");req.Header.Set("Authorization","Bearer test-enrollment-secret")
	rec:=httptest.NewRecorder();s.Handler().ServeHTTP(rec,req);if rec.Code!=http.StatusOK{t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String())}
	s.mu.RLock();_,deviceExists:=s.devices["device-1"];_,sessionExists:=s.sessions["session-1"];s.mu.RUnlock()
	if deviceExists||sessionExists{t.Fatal("device or its session survived revocation")}
}

func TestRateLimitRejectsExcessRequests(t *testing.T){
 s:=testServer()
 handler:=s.rateLimit(1,time.Minute,http.HandlerFunc(func(w http.ResponseWriter,_ *http.Request){w.WriteHeader(http.StatusNoContent)}))
 first:=httptest.NewRecorder();handler.ServeHTTP(first,httptest.NewRequest(http.MethodPost,"/test",nil))
 second:=httptest.NewRecorder();handler.ServeHTTP(second,httptest.NewRequest(http.MethodPost,"/test",nil))
 if first.Code!=http.StatusNoContent{t.Fatalf("first status=%d",first.Code)}
 if second.Code!=http.StatusTooManyRequests{t.Fatalf("second status=%d",second.Code)}
}

func TestSessionBuffersSignalingUntilViewerConnects(t *testing.T){
 session:=&sessionRecord{}
 message:=SignalMessage{Type:"session.offer",SessionID:"session-1",Payload:map[string]string{"sdp":"offer"}}
 session.writeClient(context.Background(),message)
 if len(session.pending)!=1 || session.pending[0].Type!="session.offer"{t.Fatalf("pending signaling was not buffered: %#v",session.pending)}
}
func TestSessionPendingSignalingQueueIsBounded(t *testing.T){
 session:=&sessionRecord{}
 for i:=0;i<200;i++{session.writeClient(context.Background(),SignalMessage{Type:"session.ice_candidate",SessionID:"session-1"})}
 if len(session.pending)!=128{t.Fatalf("pending queue length=%d, want 128",len(session.pending))}
}

func TestSignalTypesAreDirectional(t *testing.T) {
	for _, typ := range []string{"session.offer", "session.connected", "session.failed", "session.close", "session.ice_candidate"} {
		if !validDeviceSignalType(typ) { t.Errorf("device should be allowed to send %s", typ) }
	}
	for _, typ := range []string{"session.answer", "session.close", "session.ice_candidate"} {
		if !validClientSignalType(typ) { t.Errorf("client should be allowed to send %s", typ) }
	}
	for _, typ := range []string{"session.offer", "session.connected", "session.failed"} {
		if validClientSignalType(typ) { t.Errorf("client must not impersonate device with %s", typ) }
	}
	if validDeviceSignalType("session.answer") { t.Error("device must not send viewer answer messages") }
}

func TestDeleteExpiredSessionsRemovesExpiredAndKeepsLiveSessions(t *testing.T) {
	s := testServer()
	now := time.Now().UTC()
	expired := &sessionRecord{ID: "expired", DeviceID: "device-1", ExpiresAt: now.Add(-time.Second)}
	live := &sessionRecord{ID: "live", DeviceID: "device-1", ExpiresAt: now.Add(time.Minute)}
	s.sessions[expired.ID] = expired
	s.sessions[live.ID] = live

	s.DeleteExpiredSessions(now)

	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.sessions[expired.ID]; ok { t.Fatal("expired session remained in memory") }
	if _, ok := s.sessions[live.ID]; !ok { t.Fatal("live session was removed") }
}

func TestReadyzFailsWhenStoreIsNotConfigured(t *testing.T) {
	s := testServer()
	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("readyz status=%d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
}

func TestValidateConfigRequiresStrongSecrets(t *testing.T) {
	s := testServer()
	if err := s.ValidateConfig(); err == nil { t.Fatal("weak secrets were accepted") }
	s.enrollmentKey = "0123456789abcdef0123456789abcdef"
	s.sessionKey = "abcdef0123456789abcdef0123456789"
	if err := s.ValidateConfig(); err != nil { t.Fatalf("valid secrets rejected: %v", err) }
}

func TestValidateConfigRequiresTurnSecretWhenTurnIsEnabled(t *testing.T) {
	s := testServer()
	s.enrollmentKey = "0123456789abcdef0123456789abcdef"
	s.sessionKey = "abcdef0123456789abcdef0123456789"
	s.turnURLs = []string{"turn:turn.example.com:3478"}
	if err := s.ValidateConfig(); err == nil { t.Fatal("TURN without shared secret was accepted") }
	s.turnSecret = "fedcba9876543210fedcba9876543210"
	if err := s.ValidateConfig(); err != nil { t.Fatalf("valid TURN config rejected: %v", err) }
}

func TestDeviceDisconnectTerminatesItsSessions(t *testing.T) {
	s := testServer()
	connection := &peer{}
	s.online["device-1"] = connection
	s.sessions["session-1"] = &sessionRecord{ID: "session-1", DeviceID: "device-1"}
	s.sessions["session-2"] = &sessionRecord{ID: "session-2", DeviceID: "device-1"}
	s.sessions["other-session"] = &sessionRecord{ID: "other-session", DeviceID: "device-2"}

	s.handleDeviceDisconnect("device-1", connection)

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.online["device-1"] != nil { t.Fatal("device remained online after disconnect") }
	if _, ok := s.sessions["session-1"]; ok { t.Fatal("device session 1 survived disconnect") }
	if _, ok := s.sessions["session-2"]; ok { t.Fatal("device session 2 survived disconnect") }
	if _, ok := s.sessions["other-session"]; !ok { t.Fatal("unrelated device session was removed") }
}

func TestStaleDeviceDisconnectDoesNotTerminateReplacementSessions(t *testing.T) {
	s := testServer()
	oldConnection := &peer{}
	newConnection := &peer{}
	s.online["device-1"] = newConnection
	s.sessions["session-1"] = &sessionRecord{ID: "session-1", DeviceID: "device-1"}

	s.handleDeviceDisconnect("device-1", oldConnection)

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.online["device-1"] != newConnection { t.Fatal("replacement connection was removed") }
	if _, ok := s.sessions["session-1"]; !ok { t.Fatal("replacement session was terminated by stale disconnect") }
}

func TestTenantAdminAndAuditExportRequireEnrollmentCredential(t *testing.T) {
 s:=testServer()
 cases:=[]struct{method,path,body string}{
  {http.MethodPut,"/v1/tenants/tenant-a/quota",`{"device_limit":10,"session_limit":10}`},
  {http.MethodGet,"/v1/tenants/tenant-a/usage",""},
  {http.MethodGet,"/v1/audit/events?tenant_id=tenant-a",""},
 }
 for _,tc:=range cases { req:=httptest.NewRequest(tc.method,tc.path,bytes.NewBufferString(tc.body));rec:=httptest.NewRecorder();s.Handler().ServeHTTP(rec,req);if rec.Code!=http.StatusUnauthorized{t.Errorf("%s %s status=%d, want unauthorized",tc.method,tc.path,rec.Code)} }
}
