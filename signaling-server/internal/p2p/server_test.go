package p2p

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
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
