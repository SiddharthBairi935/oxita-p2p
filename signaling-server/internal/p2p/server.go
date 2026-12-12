package p2p

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"log"
	"net/http"
	"net"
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
	OwnerInstanceID string
	clientMu sync.RWMutex
	Client *peer
	pending []SignalMessage
}
func(s *sessionRecord)writeClient(ctx context.Context,msg SignalMessage){
	s.clientMu.Lock();client:=s.Client
	if client==nil { if len(s.pending)<128 { s.pending=append(s.pending,msg) }; s.clientMu.Unlock(); return }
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
	allowedOrigins []string
	rateMu sync.Mutex
	rate map[string]rateWindow
	tenantMaxDevices int
	tenantMaxSessions int
	instanceID string
}
func NewFromEnv()*Server{
	instanceID:=strings.TrimSpace(os.Getenv("OXITA_P2P_INSTANCE_ID")); if instanceID=="" { instanceID,_=randomToken(12) }
	return &Server{enrollmentKey:os.Getenv("OXITA_P2P_ENROLLMENT_KEY"),sessionKey:os.Getenv("OXITA_P2P_SESSION_SIGNING_KEY"),stunURLs:splitCSV(os.Getenv("OXITA_P2P_STUN_URLS")),turnURLs:splitCSV(os.Getenv("OXITA_P2P_TURN_URLS")),turnSecret:os.Getenv("OXITA_P2P_TURN_SHARED_SECRET"),allowedOrigins:splitCSV(os.Getenv("OXITA_P2P_ALLOWED_ORIGINS")),rate:map[string]rateWindow{},tenantMaxDevices:EnvPositiveInt("OXITA_P2P_TENANT_MAX_DEVICES",1000),tenantMaxSessions:EnvPositiveInt("OXITA_P2P_TENANT_MAX_SESSIONS",100),instanceID:instanceID,devices:map[string]deviceRecord{},online:map[string]*peer{},sessions:map[string]*sessionRecord{}}
}
func (s *Server) ValidateConfig() error {
	if len(s.enrollmentKey) < 32 {
		return fmt.Errorf("OXITA_P2P_ENROLLMENT_KEY must contain at least 32 bytes")
	}
	if len(s.sessionKey) < 32 {
		return fmt.Errorf("OXITA_P2P_SESSION_SIGNING_KEY must contain at least 32 bytes")
	}
	if len(s.turnURLs) > 0 && len(s.turnSecret) < 32 {
		return fmt.Errorf("OXITA_P2P_TURN_SHARED_SECRET must contain at least 32 bytes when TURN URLs are configured")
	}
	for _, raw := range append(append([]string{}, s.stunURLs...), s.turnURLs...) {
		if !(strings.HasPrefix(raw, "stun:") || strings.HasPrefix(raw, "stuns:") || strings.HasPrefix(raw, "turn:") || strings.HasPrefix(raw, "turns:")) {
			return fmt.Errorf("unsupported ICE server URL scheme: %q", raw)
		}
	}
	return nil
}
func (s *Server) ConfigureStore(ctx context.Context, store *PostgresStore) error {
 if store == nil { return ErrStoreNotConfigured }
 // Session authorization and routing are shared in PostgreSQL. A restarted replica
 // rehydrates viewer sessions when a client WebSocket attaches; live sockets reconnect.
 devices,_,err:=store.Load(ctx); if err!=nil { return err }

 s.mu.Lock()
 for _,d:=range devices { s.devices[d.Device.ID]=d }
 s.store=store
 s.mu.Unlock()
 return nil
}
type rateWindow struct { started time.Time; count int }
func EnvPositiveInt(key string, fallback int) int { value:=strings.TrimSpace(os.Getenv(key)); if value=="" { return fallback }; parsed,err:=strconv.Atoi(value); if err!=nil || parsed<1 { return fallback }; return parsed }
func splitCSV(value string)[]string{var out []string;for _,item:=range strings.Split(value,","){if item=strings.TrimSpace(item);item!=""{out=append(out,item)}};return out}
func(s *Server)Handler()http.Handler{
	mux:=http.NewServeMux()
	mux.HandleFunc("POST /v1/devices/enroll",s.rateLimit(10,time.Minute,s.enroll))
	mux.HandleFunc("GET /v1/devices/{deviceID}/ws",s.rateLimit(30,time.Minute,s.deviceSocket))
	mux.HandleFunc("POST /v1/devices/{deviceID}/rotate-token",s.rateLimit(5,time.Minute,s.rotateDeviceToken))
	mux.HandleFunc("DELETE /v1/devices/{deviceID}",s.rateLimit(10,time.Minute,s.revokeDevice))
	mux.HandleFunc("PUT /v1/tenants/{tenantID}/quota",s.setTenantQuota)
	mux.HandleFunc("GET /v1/tenants/{tenantID}/usage",s.getTenantUsage)
	mux.HandleFunc("GET /v1/audit/events",s.exportAuditEvents)
	mux.HandleFunc("GET /v1/audit/verify",s.verifyAuditChain)
	mux.HandleFunc("POST /v1/sessions",s.rateLimit(60,time.Minute,s.createSession))
	mux.HandleFunc("GET /v1/sessions/{sessionID}/ws",s.rateLimit(60,time.Minute,s.clientSocket))
	mux.HandleFunc("GET /healthz",func(w http.ResponseWriter,_ *http.Request){writeJSON(w,http.StatusOK,map[string]string{"status":"ok","service":"oxita-p2p"})})
	mux.HandleFunc("GET /metrics",s.metrics)
	mux.HandleFunc("GET /readyz",func(w http.ResponseWriter,r *http.Request){if s.enrollmentKey==""||s.sessionKey==""||s.store==nil{writeJSON(w,http.StatusServiceUnavailable,map[string]string{"status":"not_configured_or_database_unavailable"});return};ctx,cancel:=context.WithTimeout(r.Context(),2*time.Second);defer cancel();if err:=s.store.Ping(ctx);err!=nil{writeJSON(w,http.StatusServiceUnavailable,map[string]string{"status":"database_unavailable"});return};writeJSON(w,http.StatusOK,map[string]string{"status":"ready","service":"oxita-p2p","persistence":"postgresql"})})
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
 if s.store!=nil { if err:=s.store.SaveDevice(r.Context(),record,s.tenantMaxDevices); err!=nil { if errors.Is(err,ErrTenantQuotaExceeded) { writeJSON(w,http.StatusTooManyRequests,map[string]string{"error":"tenant_device_quota_exceeded"}); return }; writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"device_persistence_failed"}); return } }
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
	invalidated:=make([]*sessionRecord,0)
	for sessionID,session:=range s.sessions{if session.DeviceID==id{delete(s.sessions,sessionID);invalidated=append(invalidated,session)}}
	connected:=s.online[id]; delete(s.online,id)
	s.mu.Unlock()
	for _,session:=range invalidated{s.terminateSession(session,"device token rotated")}
	if connected!=nil { _ = connected.conn.Close(websocket.StatusPolicyViolation,"device token rotated; reconnect required") }
	writeJSON(w,http.StatusOK,map[string]string{"device_token":newToken})
}
func(s *Server)revokeDevice(w http.ResponseWriter,r *http.Request){
	if s.enrollmentKey==""||!secureEqual(bearer(r.Header.Get("Authorization")),s.enrollmentKey){writeJSON(w,http.StatusUnauthorized,map[string]string{"error":"unauthorized"});return}
	id:=r.PathValue("deviceID");s.mu.Lock()
	if _,ok:=s.devices[id];!ok{s.mu.Unlock();writeJSON(w,http.StatusNotFound,map[string]string{"error":"device_not_found"});return}
	if s.store!=nil { if err:=s.store.DeleteDevice(r.Context(),id); err!=nil { s.mu.Unlock(); writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"device_persistence_failed"}); return } }
	delete(s.devices,id);peer:=s.online[id];delete(s.online,id)
	invalidated:=make([]*sessionRecord,0)
	for sessionID,session:=range s.sessions{if session.DeviceID==id{delete(s.sessions,sessionID);invalidated=append(invalidated,session)}}
	s.mu.Unlock()
	for _,session:=range invalidated{s.terminateSession(session,"device revoked")}
	if peer!=nil{_ = peer.conn.Close(websocket.StatusPolicyViolation,"device revoked")}
	writeJSON(w,http.StatusOK,map[string]string{"status":"revoked","device_id":id})
}
func(s *Server)deviceSocket(w http.ResponseWriter,r *http.Request){
 id:=r.PathValue("deviceID");token:=bearer(r.Header.Get("Authorization"))
 s.mu.RLock();record,ok:=s.devices[id];s.mu.RUnlock()
 if !ok||token==""||!secureEqual(hashToken(token),record.TokenHash){writeJSON(w,http.StatusUnauthorized,map[string]string{"error":"unauthorized"});return}
 conn,err:=websocket.Accept(w,r,&websocket.AcceptOptions{OriginPatterns:s.allowedOrigins});if err!=nil{return};conn.SetReadLimit(maxSignalBytes)
 p:=&peer{conn:conn};connectionID,_:=randomToken(12)
 if s.store!=nil { ctx,cancel:=context.WithTimeout(r.Context(),3*time.Second);err:=s.store.RegisterPresence(ctx,id,s.instanceID,connectionID,30*time.Second);cancel();if err!=nil{_=conn.Close(websocket.StatusInternalError,"presence registration failed");return} }
 s.mu.Lock();old:=s.online[id];s.online[id]=p;s.mu.Unlock()
 if s.store!=nil{go s.refreshPresence(r.Context(),id,connectionID,p)}
 if old!=nil{_=old.conn.Close(websocket.StatusPolicyViolation,"device reconnected")}
 defer func(){s.handleDeviceDisconnect(id,p,connectionID);_=conn.Close(websocket.StatusNormalClosure,"device disconnected")}()
 for{
  _,data,err:=conn.Read(r.Context());if err!=nil{return}
  var msg SignalMessage
  if json.Unmarshal(data,&msg)!=nil||!validDeviceSignalType(msg.Type)||msg.SessionID==""{continue}
  if s.store==nil{continue}
  route,routeErr:=s.store.GetSessionRoute(r.Context(),msg.SessionID)
  if routeErr!=nil||route.DeviceID!=id{continue}
  targetInstance:=route.ClientInstanceID
  if targetInstance==""{targetInstance=route.OwnerInstanceID}
  if targetInstance==""{continue}
  if enqueueErr:=s.store.EnqueueSignal(r.Context(),targetInstance,"client",msg.SessionID,msg.SessionID,msg);enqueueErr!=nil{return}
 }
}

func(s *Server)createSession(w http.ResponseWriter,r *http.Request){
 claims,err:=parseSessionGrant(bearer(r.Header.Get("Authorization")),s.sessionKey)
 if err!=nil||!hasScope(claims.Scopes,"media:view"){writeJSON(w,http.StatusUnauthorized,map[string]string{"error":"valid VMS media:view grant required"});return}
 s.deleteExpiredSessions(time.Now())
 s.mu.Lock()
 device,ok:=s.devices[claims.DeviceID]
 devicePeer:=s.online[claims.DeviceID]
 deviceInstanceID:=s.instanceID
 if devicePeer==nil && s.store!=nil { presence,presenceErr:=s.store.LookupPresence(r.Context(),claims.DeviceID); if presenceErr==nil { deviceInstanceID=presence.InstanceID } else { deviceInstanceID="" } }
 if !ok||device.Device.TenantID!=claims.TenantID{s.mu.Unlock();writeJSON(w,http.StatusNotFound,map[string]string{"error":"device_not_found"});return}
 if deviceInstanceID==""{s.mu.Unlock();writeJSON(w,http.StatusConflict,map[string]string{"error":"device_offline"});return}
 sourceID:=strings.TrimSpace(claims.SourceID); if device.Device.EndpointType==EndpointGateway && sourceID=="" { sourceID="default" }
 active:=0
 for _,existing:=range s.sessions{if existing.DeviceID==claims.DeviceID{active++}}
 if active>=4{s.mu.Unlock();writeJSON(w,http.StatusTooManyRequests,map[string]string{"error":"device_session_limit_reached"});return}
 id,err:=randomToken(18);if err!=nil{s.mu.Unlock();writeJSON(w,http.StatusInternalServerError,map[string]string{"error":"id_generation_failed"});return}
 clientToken,err:=randomToken(32);if err!=nil{s.mu.Unlock();writeJSON(w,http.StatusInternalServerError,map[string]string{"error":"token_generation_failed"});return}
 expires:=time.Now().Add(sessionTTL)
 session:=&sessionRecord{ID:id,TenantID:claims.TenantID,DeviceID:claims.DeviceID,ClientHash:hashToken(clientToken),ExpiresAt:expires,OwnerInstanceID:s.instanceID}
 if s.store!=nil { if err:=s.store.SaveSession(r.Context(),session,s.tenantMaxSessions,s.instanceID);err!=nil{s.mu.Unlock();if errors.Is(err,ErrTenantQuotaExceeded){writeJSON(w,http.StatusTooManyRequests,map[string]string{"error":"tenant_session_quota_exceeded"});return};writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"session_persistence_failed"});return} }
 s.sessions[id]=session
 s.mu.Unlock()
 if err:=devicePeer.write(r.Context(),SignalMessage{Type:"session.request",SessionID:id,Payload:map[string]any{"client_id":claims.Subject,"source_id":sourceID,"expires_at":expires,"ice_servers":s.iceServers()}});err!=nil{s.deleteSession(id);writeJSON(w,http.StatusBadGateway,map[string]string{"error":"device_unreachable"});return}
 writeJSON(w,http.StatusCreated,CreateSessionResponse{SessionID:id,ClientToken:clientToken,ExpiresAt:expires,ICEServers:s.iceServers()})
}

func(s *Server)clientSocket(w http.ResponseWriter,r *http.Request){
 id:=r.PathValue("sessionID");token:=bearer(r.Header.Get("Authorization"))
 if token==""{writeJSON(w,http.StatusUnauthorized,map[string]string{"error":"invalid_or_expired_session"});return}
 s.mu.Lock();session:=s.sessions[id]
 if session==nil&&s.store!=nil{
  loaded,err:=s.store.GetSessionForClient(r.Context(),id,hashToken(token))
  if err==nil{session=loaded;s.sessions[id]=session}
 }
 if session==nil||time.Now().After(session.ExpiresAt)||!secureEqual(hashToken(token),session.ClientHash){s.mu.Unlock();writeJSON(w,http.StatusUnauthorized,map[string]string{"error":"invalid_or_expired_session"});return}
 if s.online[session.DeviceID]==nil{
  if s.store==nil{s.mu.Unlock();writeJSON(w,http.StatusConflict,map[string]string{"error":"device_offline"});return}
  if _,err:=s.store.LookupPresence(r.Context(),session.DeviceID);err!=nil{s.mu.Unlock();writeJSON(w,http.StatusConflict,map[string]string{"error":"device_offline"});return}
 }
 session.clientMu.Lock()
 if session.Client!=nil{session.clientMu.Unlock();s.mu.Unlock();writeJSON(w,http.StatusConflict,map[string]string{"error":"session_client_already_connected"});return}
 conn,err:=websocket.Accept(w,r,&websocket.AcceptOptions{OriginPatterns:s.allowedOrigins});if err!=nil{session.clientMu.Unlock();s.mu.Unlock();return};conn.SetReadLimit(maxSignalBytes)
 connectionID,_:=randomToken(12)
 if s.store!=nil{
  attached,attachErr:=s.store.AttachSessionClient(r.Context(),id,s.instanceID,connectionID,30*time.Second)
  if attachErr!=nil||!attached{session.clientMu.Unlock();s.mu.Unlock();_=conn.Close(websocket.StatusPolicyViolation,"session client already connected");return}
 }
 client:=&peer{conn:conn};session.Client=client;session.clientMu.Unlock();s.mu.Unlock()
 if s.store!=nil{go s.refreshClientPresence(r.Context(),session,connectionID,client)}
 defer func(){
  if s.store!=nil{ctx,cancel:=context.WithTimeout(context.Background(),2*time.Second);_=s.store.ClearSessionClient(ctx,id,s.instanceID,connectionID,session.OwnerInstanceID);cancel()}
  session.clientMu.Lock();if session.Client==client{session.Client=nil};session.clientMu.Unlock()
  if session.OwnerInstanceID!=""&&session.OwnerInstanceID!=s.instanceID{s.mu.Lock();if s.sessions[id]==session{delete(s.sessions,id)};s.mu.Unlock()}
  _=conn.Close(websocket.StatusNormalClosure,"client disconnected")
 }()
 for{
  _,data,err:=conn.Read(r.Context());if err!=nil{return}
  var msg SignalMessage
  if json.Unmarshal(data,&msg)!=nil||msg.SessionID!=id||!validClientSignalType(msg.Type){continue}
  s.mu.RLock();target:=s.online[session.DeviceID];s.mu.RUnlock()
  if target!=nil{if target.write(r.Context(),msg)!=nil{return}}else{
   if s.store==nil{return}
   presence,presenceErr:=s.store.LookupPresence(r.Context(),session.DeviceID)
   if presenceErr!=nil||s.store.EnqueueSignal(r.Context(),presence.InstanceID,"device",session.DeviceID,id,msg)!=nil{return}
  }
  if msg.Type=="session.close"||msg.Type=="session.failed"{s.deleteSession(id);return}
 }
}

func(s *Server) refreshPresence(ctx context.Context,deviceID,connectionID string,connection *peer) {
 ticker:=time.NewTicker(10*time.Second); defer ticker.Stop()
 for { select { case <-ctx.Done(): return; case <-ticker.C:
  c,cancel:=context.WithTimeout(ctx,3*time.Second)
  ok,err:=s.store.RefreshPresence(c,deviceID,s.instanceID,connectionID,30*time.Second); cancel()
  if err!=nil || !ok { _=connection.conn.Close(websocket.StatusPolicyViolation,"device presence lease lost"); return }
 } }
}
func(s *Server) refreshClientPresence(ctx context.Context,session *sessionRecord,connectionID string,connection *peer){
 ticker:=time.NewTicker(10*time.Second);defer ticker.Stop()
 for{select{case <-ctx.Done():return;case <-ticker.C:c,cancel:=context.WithTimeout(ctx,3*time.Second);ok,err:=s.store.RefreshSessionClient(c,session.ID,s.instanceID,connectionID,30*time.Second);cancel();if err!=nil||!ok{_=connection.conn.Close(websocket.StatusPolicyViolation,"viewer presence lease lost");return}}}
}
func(s *Server) RunCluster(ctx context.Context) {
 if s.store==nil { return }
 ticker:=time.NewTicker(150*time.Millisecond); defer ticker.Stop()
 cleanup:=time.NewTicker(5*time.Minute); defer cleanup.Stop()
 for { select { case <-ctx.Done(): return; case <-ticker.C:
  c,cancel:=context.WithTimeout(ctx,2*time.Second)
  messages,err:=s.store.ClaimSignals(c,s.instanceID,64,10*time.Second)
  if err==nil { for _,item:=range messages { if s.deliverClusterSignal(c,item)==nil { _=s.store.AckSignal(c,item.ID) } } }
  cancel()
 case <-cleanup.C:
  c,cancel:=context.WithTimeout(ctx,3*time.Second); _=s.store.CleanupClusterState(c); cancel()
 } }
}
func(s *Server) deliverClusterSignal(ctx context.Context,item ClusterSignal) error {
 switch item.TargetKind {
 case "device":
  s.mu.RLock(); target:=s.online[item.TargetID]; s.mu.RUnlock()
  if target==nil { return errors.New("target device is not connected to this instance") }
  return target.write(ctx,item.Message)
 case "client":
  s.mu.RLock(); session:=s.sessions[item.SessionID]; s.mu.RUnlock()
  if session==nil && s.store!=nil {
   loaded,err:=s.store.GetSession(ctx,item.SessionID);if err==nil { session=loaded;s.mu.Lock();s.sessions[item.SessionID]=session;s.mu.Unlock() }
  }
  if session==nil { return errors.New("target session is not available on this instance") }
  session.clientMu.RLock();client:=session.Client;session.clientMu.RUnlock()
  if client==nil { if item.Message.Type=="session.close" || item.Message.Type=="session.failed" { s.deleteSession(item.SessionID); return nil }; return errors.New("viewer WebSocket is not connected to this instance") }
  if err:=client.write(ctx,item.Message);err!=nil{return err}
  if item.Message.Type=="session.close" || item.Message.Type=="session.failed" { s.deleteSession(item.SessionID) }
  return nil
 default: return errors.New("unknown signaling queue target kind")
 }
}
func(s *Server) audit(ctx context.Context,event AuditEvent) { if s.store==nil{return}; c,cancel:=context.WithTimeout(ctx,2*time.Second); defer cancel(); if err:=s.store.WriteAudit(c,event); err!=nil { log.Printf("P2P audit persistence failed action=%s device=%s session=%s: %v",event.Action,event.DeviceID,event.SessionID,err) } }
func(s *Server)iceServers()[]ICEServer{
	var result []ICEServer
	if len(s.stunURLs)>0{result=append(result,ICEServer{URLs:s.stunURLs})}
	if len(s.turnURLs)>0&&s.turnSecret!=""{expiry:=time.Now().Add(10*time.Minute).Unix();username:=fmt.Sprintf("%d:oxita",expiry);mac:=hmac.New(sha256.New,[]byte(s.turnSecret));_,_=mac.Write([]byte(username));result=append(result,ICEServer{URLs:s.turnURLs,Username:username,Credential:base64.StdEncoding.EncodeToString(mac.Sum(nil))})}
	return result
}
// Signal types are directional. A device can publish an offer and ICE; a
// viewer can answer and publish ICE. Restricting directions prevents either
// authenticated peer from impersonating the other side of negotiation.
func validDeviceSignalType(value string)bool{switch value{case "session.offer","session.ice_candidate","session.connected","session.failed","session.close":return true;default:return false}}
func validClientSignalType(value string)bool{switch value{case "session.answer","session.ice_candidate","session.close":return true;default:return false}}
func randomToken(size int)(string,error){data:=make([]byte,size);if _,err:=rand.Read(data);err!=nil{return "",err};return base64.RawURLEncoding.EncodeToString(data),nil}
func writeJSON(w http.ResponseWriter,status int,value any){w.Header().Set("Content-Type","application/json");w.Header().Set("Cache-Control","no-store");w.WriteHeader(status);_ = json.NewEncoder(w).Encode(value)}
func(s *Server)rateLimit(max int,window time.Duration,next http.HandlerFunc)http.HandlerFunc{
 return func(w http.ResponseWriter,r *http.Request){
  host:=r.RemoteAddr
  if parsed,_,err:=net.SplitHostPort(host);err==nil{host=parsed}
  pattern:=r.Pattern; if pattern==""{pattern=r.URL.Path}; key:=r.Method+":"+pattern+":"+host
  now:=time.Now()
  if s.store!=nil {
   ctx,cancel:=context.WithTimeout(r.Context(),2*time.Second)
   allowed,err:=s.store.AllowRate(ctx,key,max,window)
   cancel()
   if err!=nil { writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"rate_limit_store_unavailable"});return }
   if !allowed { writeJSON(w,http.StatusTooManyRequests,map[string]string{"error":"rate_limit_exceeded"});return }
   next(w,r)
   return
  }
  s.rateMu.Lock()
  if s.rate==nil{s.rate=map[string]rateWindow{}}
  entry:=s.rate[key]
  if entry.started.IsZero()||now.Sub(entry.started)>=window{entry=rateWindow{started:now}}
  entry.count++
  s.rate[key]=entry
  if len(s.rate)>4096{for k,v:=range s.rate{if now.Sub(v.started)>2*window{delete(s.rate,k)}}}
  limited:=entry.count>max
  s.rateMu.Unlock()
  if limited{writeJSON(w,http.StatusTooManyRequests,map[string]string{"error":"rate_limit_exceeded"});return}
  next(w,r)
 }
}
func securityHeaders(next http.Handler)http.Handler{return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.Header().Set("X-Content-Type-Options","nosniff");w.Header().Set("X-Frame-Options","DENY");w.Header().Set("Referrer-Policy","no-referrer");next.ServeHTTP(w,r)})}

func(s *Server) metrics(w http.ResponseWriter,r *http.Request) {
 if s.enrollmentKey=="" || !secureEqual(bearer(r.Header.Get("Authorization")),s.enrollmentKey) { http.Error(w,"unauthorized",http.StatusUnauthorized);return }
 if s.store==nil { http.Error(w,"database unavailable",http.StatusServiceUnavailable);return }
 ctx,cancel:=context.WithTimeout(r.Context(),2*time.Second);defer cancel()
 stats,err:=s.store.ClusterStats(ctx);if err!=nil { http.Error(w,"metrics unavailable",http.StatusServiceUnavailable);return }
 w.Header().Set("Content-Type","text/plain; version=0.0.4")
 _,_=fmt.Fprintf(w,"oxita_p2p_online_devices %d\noxita_p2p_active_sessions %d\noxita_p2p_pending_signals %d\n",stats.OnlineDevices,stats.ActiveSessions,stats.PendingSignals)
}
