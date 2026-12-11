package p2p

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
	"github.com/coder/websocket"
)
const maxSignalBytes=64<<10
const sessionTTL=5*time.Minute
type deviceRecord struct { Device Device; TokenHash string }
type peer struct { conn *websocket.Conn; mu sync.Mutex }
func(p *peer)write(ctx context.Context,value any)error{
	p.mu.Lock();defer p.mu.Unlock()
	data,err:=json.Marshal(value);if err!=nil{return err}
	return p.conn.Write(ctx,websocket.MessageText,data)
}
type sessionRecord struct{
	ID string
	TenantID string
	DeviceID string
	ClientHash string
	ExpiresAt time.Time
	clientMu sync.RWMutex
	Client *peer
	pending []SignalMessage
}
func(s *sessionRecord)writeClient(ctx context.Context,msg SignalMessage){
	s.clientMu.Lock();client:=s.Client
	if client==nil { s.pending=append(s.pending,msg); s.clientMu.Unlock(); return }
	s.clientMu.Unlock(); _=client.write(ctx,msg)
}
type Server struct{
	enrollmentKey string
	sessionKey string
	stunURLs []string
	turnURLs []string
	turnSecret string
	mu sync.RWMutex
	devices map[string]deviceRecord
	online map[string]*peer
	sessions map[string]*sessionRecord
	store *PostgresStore
}
func NewFromEnv()*Server{
	return &Server{enrollmentKey:os.Getenv("OXITA_P2P_ENROLLMENT_KEY"),sessionKey:os.Getenv("OXITA_P2P_SESSION_SIGNING_KEY"),stunURLs:splitCSV(os.Getenv("OXITA_P2P_STUN_URLS")),turnURLs:splitCSV(os.Getenv("OXITA_P2P_TURN_URLS")),turnSecret:os.Getenv("OXITA_P2P_TURN_SHARED_SECRET"),devices:map[string]deviceRecord{},online:map[string]*peer{},sessions:map[string]*sessionRecord{}}
}
func (s *Server) ConfigureStore(ctx context.Context, store *PostgresStore) error {
 if store == nil { return ErrStoreNotConfigured }
 devices,sessions,err:=store.Load(ctx); if err!=nil { return err }
 s.mu.Lock()
 for _,d:=range devices { s.devices[d.Device.ID]=d }
 for _,session:=range sessions { s.sessions[session.ID]=session }
 s.store=store
 s.mu.Unlock()
 return nil
}
func splitCSV(value string)[]string{var out []string;for _,item:=range strings.Split(value,","){if item=strings.TrimSpace(item);item!=""{out=append(out,item)}};return out}
func(s *Server)Handler()http.Handler{
	mux:=http.NewServeMux()
	mux.HandleFunc("POST /v1/devices/enroll",s.enroll)
	mux.HandleFunc("GET /v1/devices/{deviceID}/ws",s.deviceSocket)
	mux.HandleFunc("POST /v1/devices/{deviceID}/rotate-token",s.rotateDeviceToken)
	mux.HandleFunc("DELETE /v1/devices/{deviceID}",s.revokeDevice)
	mux.HandleFunc("POST /v1/sessions",s.createSession)
	mux.HandleFunc("GET /v1/sessions/{sessionID}/ws",s.clientSocket)
	mux.HandleFunc("GET /healthz",func(w http.ResponseWriter,_ *http.Request){writeJSON(w,http.StatusOK,map[string]string{"status":"ok","service":"oxita-p2p"})})
	mux.HandleFunc("GET /readyz",func(w http.ResponseWriter,_ *http.Request){if s.enrollmentKey==""||s.sessionKey==""||s.store==nil{writeJSON(w,http.StatusServiceUnavailable,map[string]string{"status":"not_configured_or_database_unavailable"});return};writeJSON(w,http.StatusOK,map[string]string{"status":"ready","service":"oxita-p2p","persistence":"postgresql"})})
	return securityHeaders(mux)
}
func(s *Server)enroll(w http.ResponseWriter,r *http.Request){
	if s.enrollmentKey==""||!secureEqual(bearer(r.Header.Get("Authorization")),s.enrollmentKey){writeJSON(w,http.StatusUnauthorized,map[string]string{"error":"unauthorized"});return}
	r.Body=http.MaxBytesReader(w,r.Body,8192)
	var req EnrollRequest
	if err:=json.NewDecoder(r.Body).Decode(&req);err!=nil{writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid_json"});return}
	req.TenantID=strings.TrimSpace(req.TenantID);req.DisplayName=strings.TrimSpace(req.DisplayName)
	if req.TenantID==""||req.DisplayName==""||(req.EndpointType!=EndpointCamera&&req.EndpointType!=EndpointGateway){writeJSON(w,http.StatusBadRequest,map[string]string{"error":"tenant_id, display_name and valid endpoint_type are required"});return}
	id,err:=randomToken(18);if err!=nil{writeJSON(w,http.StatusInternalServerError,map[string]string{"error":"id_generation_failed"});return}
	token,err:=randomToken(32);if err!=nil{writeJSON(w,http.StatusInternalServerError,map[string]string{"error":"token_generation_failed"});return}
	device:=Device{ID:id,TenantID:req.TenantID,DisplayName:req.DisplayName,EndpointType:req.EndpointType,CreatedAt:time.Now().UTC()}
 record:=deviceRecord{Device:device,TokenHash:hashToken(token)}
 if s.store!=nil { if err:=s.store.SaveDevice(r.Context(),record); err!=nil { writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"device_persistence_failed"}); return } }
 s.mu.Lock();s.devices[id]=record;s.mu.Unlock()
	writeJSON(w,http.StatusCreated,EnrollResponse{Device:device,Token:token})
}
func(s *Server)rotateDeviceToken(w http.ResponseWriter,r *http.Request){
	id:=r.PathValue("deviceID");oldToken:=bearer(r.Header.Get("Authorization"))
	s.mu.Lock();record,ok:=s.devices[id]
	if !ok||oldToken==""||!secureEqual(hashToken(oldToken),record.TokenHash){s.mu.Unlock();writeJSON(w,http.StatusUnauthorized,map[string]string{"error":"unauthorized"});return}
	newToken,err:=randomToken(32);if err!=nil{s.mu.Unlock();writeJSON(w,http.StatusInternalServerError,map[string]string{"error":"token_generation_failed"});return}
	record.TokenHash=hashToken(newToken)
	if s.store!=nil { if err:=s.store.RotateDevice(r.Context(),record); err!=nil { s.mu.Unlock(); writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"device_persistence_failed"}); return } }
	s.devices[id]=record
	for sessionID,session:=range s.sessions{if session.DeviceID==id{delete(s.sessions,sessionID)}}
	connected:=s.online[id]; delete(s.online,id)
	s.mu.Unlock()
	if connected!=nil { _ = connected.conn.Close(websocket.StatusPolicyViolation,"device token rotated; reconnect required") }
	writeJSON(w,http.StatusOK,map[string]string{"device_token":newToken})
}
func(s *Server)revokeDevice(w http.ResponseWriter,r *http.Request){
	if s.enrollmentKey==""||!secureEqual(bearer(r.Header.Get("Authorization")),s.enrollmentKey){writeJSON(w,http.StatusUnauthorized,map[string]string{"error":"unauthorized"});return}
	id:=r.PathValue("deviceID");s.mu.Lock()
	if _,ok:=s.devices[id];!ok{s.mu.Unlock();writeJSON(w,http.StatusNotFound,map[string]string{"error":"device_not_found"});return}
	if s.store!=nil { if err:=s.store.DeleteDevice(r.Context(),id); err!=nil { s.mu.Unlock(); writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"device_persistence_failed"}); return } }
	delete(s.devices,id);peer:=s.online[id];delete(s.online,id)
	for sessionID,session:=range s.sessions{if session.DeviceID==id{delete(s.sessions,sessionID)}}
	s.mu.Unlock()
	if peer!=nil{_ = peer.conn.Close(websocket.StatusPolicyViolation,"device revoked")}
	writeJSON(w,http.StatusOK,map[string]string{"status":"revoked","device_id":id})
}
func(s *Server)deviceSocket(w http.ResponseWriter,r *http.Request){
	id:=r.PathValue("deviceID");token:=bearer(r.Header.Get("Authorization"))
	s.mu.RLock();record,ok:=s.devices[id];s.mu.RUnlock()
	if !ok||token==""||!secureEqual(hashToken(token),record.TokenHash){writeJSON(w,http.StatusUnauthorized,map[string]string{"error":"unauthorized"});return}
	conn,err:=websocket.Accept(w,r,nil);if err!=nil{return};conn.SetReadLimit(maxSignalBytes)
	p:=&peer{conn:conn};s.mu.Lock();old:=s.online[id];s.online[id]=p;s.mu.Unlock()
	if old!=nil{_ = old.conn.Close(websocket.StatusPolicyViolation,"device reconnected")}
	defer func(){s.mu.Lock();if s.online[id]==p{delete(s.online,id)};s.mu.Unlock();_ = conn.Close(websocket.StatusNormalClosure,"device disconnected")}()
	for{
		_,data,err:=conn.Read(r.Context());if err!=nil{return}
		var msg SignalMessage
		if json.Unmarshal(data,&msg)!=nil||!validSignalType(msg.Type)||msg.SessionID==""{continue}
		s.mu.RLock();session:=s.sessions[msg.SessionID];s.mu.RUnlock()
		if session==nil||session.DeviceID!=id||time.Now().After(session.ExpiresAt){continue}
		session.writeClient(r.Context(),msg)
		if msg.Type=="session.close" || msg.Type=="session.failed" { s.deleteSession(msg.SessionID) }
	}
}
func(s *Server)createSession(w http.ResponseWriter,r *http.Request){
	claims,err:=parseSessionGrant(bearer(r.Header.Get("Authorization")),s.sessionKey)
	if err!=nil||!hasScope(claims.Scopes,"media:view"){writeJSON(w,http.StatusUnauthorized,map[string]string{"error":"valid VMS media:view grant required"});return}
	s.deleteExpiredSessions(time.Now())
	s.mu.RLock();device,ok:=s.devices[claims.DeviceID];online:=s.online[claims.DeviceID]!=nil;s.mu.RUnlock()
	if !ok||device.Device.TenantID!=claims.TenantID{writeJSON(w,http.StatusNotFound,map[string]string{"error":"device_not_found"});return}
	if !online{writeJSON(w,http.StatusConflict,map[string]string{"error":"device_offline"});return}
	id,err:=randomToken(18);if err!=nil{writeJSON(w,http.StatusInternalServerError,map[string]string{"error":"id_generation_failed"});return}
	clientToken,err:=randomToken(32);if err!=nil{writeJSON(w,http.StatusInternalServerError,map[string]string{"error":"token_generation_failed"});return}
	expires:=time.Now().Add(sessionTTL)
	session:=&sessionRecord{ID:id,TenantID:claims.TenantID,DeviceID:claims.DeviceID,ClientHash:hashToken(clientToken),ExpiresAt:expires}
	if s.store!=nil { if err:=s.store.SaveSession(r.Context(),session); err!=nil { writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"session_persistence_failed"}); return } }
 s.mu.Lock();s.sessions[id]=session;devicePeer:=s.online[claims.DeviceID];s.mu.Unlock()
	if err:=devicePeer.write(r.Context(),SignalMessage{Type:"session.request",SessionID:id,Payload:map[string]any{"client_id":claims.Subject,"expires_at":expires,"ice_servers":s.iceServers()}});err!=nil{s.deleteSession(id);writeJSON(w,http.StatusBadGateway,map[string]string{"error":"device_unreachable"});return}
	writeJSON(w,http.StatusCreated,CreateSessionResponse{SessionID:id,ClientToken:clientToken,ExpiresAt:expires,ICEServers:s.iceServers()})
}
func(s *Server)clientSocket(w http.ResponseWriter,r *http.Request){
	id:=r.PathValue("sessionID");token:=bearer(r.Header.Get("Authorization"))
	s.mu.Lock();session:=s.sessions[id]
	if session==nil||time.Now().After(session.ExpiresAt)||token==""||!secureEqual(hashToken(token),session.ClientHash){s.mu.Unlock();writeJSON(w,http.StatusUnauthorized,map[string]string{"error":"invalid_or_expired_session"});return}
	if s.online[session.DeviceID]==nil{s.mu.Unlock();writeJSON(w,http.StatusConflict,map[string]string{"error":"device_offline"});return}
	session.clientMu.Lock()
	if session.Client!=nil{session.clientMu.Unlock();s.mu.Unlock();writeJSON(w,http.StatusConflict,map[string]string{"error":"session_client_already_connected"});return}
	conn,err:=websocket.Accept(w,r,nil);if err!=nil{session.clientMu.Unlock();s.mu.Unlock();return};conn.SetReadLimit(maxSignalBytes)
	client:=&peer{conn:conn};session.Client=client;pending:=session.pending;session.pending=nil;session.clientMu.Unlock();s.mu.Unlock()
	for _,queued:=range pending { if err:=client.write(r.Context(),queued); err!=nil { _=conn.Close(websocket.StatusInternalError,"pending signaling delivery failed"); return } }
	defer func(){session.clientMu.Lock();if session.Client==client{session.Client=nil};session.clientMu.Unlock();_ = conn.Close(websocket.StatusNormalClosure,"client disconnected")}()
	for{_,data,err:=conn.Read(r.Context());if err!=nil{return};var msg SignalMessage
		if json.Unmarshal(data,&msg)!=nil||msg.SessionID!=id||!validSignalType(msg.Type){continue}
		s.mu.RLock();target:=s.online[session.DeviceID];s.mu.RUnlock();if target==nil{return}
		if target.write(r.Context(),msg)!=nil{return}
		if msg.Type=="session.close" || msg.Type=="session.failed" { s.deleteSession(id); return }
	}
}
func(s *Server)iceServers()[]ICEServer{
	var result []ICEServer
	if len(s.stunURLs)>0{result=append(result,ICEServer{URLs:s.stunURLs})}
	if len(s.turnURLs)>0&&s.turnSecret!=""{expiry:=time.Now().Add(10*time.Minute).Unix();username:=fmt.Sprintf("%d:oxita",expiry);mac:=hmac.New(sha256.New,[]byte(s.turnSecret));_,_=mac.Write([]byte(username));result=append(result,ICEServer{URLs:s.turnURLs,Username:username,Credential:base64.StdEncoding.EncodeToString(mac.Sum(nil))})}
	return result
}
func validSignalType(value string)bool{switch value{case "session.offer","session.answer","session.ice_candidate","session.connected","session.failed","session.close":return true;default:return false}}
func randomToken(size int)(string,error){data:=make([]byte,size);if _,err:=rand.Read(data);err!=nil{return "",err};return base64.RawURLEncoding.EncodeToString(data),nil}
func writeJSON(w http.ResponseWriter,status int,value any){w.Header().Set("Content-Type","application/json");w.Header().Set("Cache-Control","no-store");w.WriteHeader(status);_ = json.NewEncoder(w).Encode(value)}
func securityHeaders(next http.Handler)http.Handler{return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.Header().Set("X-Content-Type-Options","nosniff");next.ServeHTTP(w,r)})}
