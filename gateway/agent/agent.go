package agent

import (
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "log"
 "sync"
 "time"

 "github.com/SiddharthBairi935/oxita-p2p/signaling-server/client"
 "github.com/coder/websocket"
)

type sessionInbox struct { messages chan client.SignalMessage; done chan struct{}; sourceID string }

type Agent struct {
 config Config
 logger *log.Logger
 writeMu sync.Mutex
 sessionsMu sync.Mutex
 sessions map[string]*sessionInbox
 maxConcurrentSessions int
 maxConcurrentPerSource int
}

func New(config Config, logger *log.Logger) (*Agent,error) {
 if err:=config.Validate(); err!=nil { return nil,err }
 if logger==nil { logger=log.Default() }
 if config.MaxConcurrentSessions<1 { config.MaxConcurrentSessions=8 }; if config.MaxConcurrentPerSource<1 { config.MaxConcurrentPerSource=4 }; return &Agent{config:config,logger:logger,sessions:map[string]*sessionInbox{},maxConcurrentSessions:config.MaxConcurrentSessions,maxConcurrentPerSource:config.MaxConcurrentPerSource},nil
}

func (a *Agent) send(ctx context.Context,conn *websocket.Conn,msg client.SignalMessage) error {
 a.writeMu.Lock(); defer a.writeMu.Unlock()
 return conn.Write(ctx,websocket.MessageText,marshal(msg))
}

func (a *Agent) Run(ctx context.Context) error {
 backoff:=time.Second
 for {
  if ctx.Err()!=nil { return ctx.Err() }
  endpoint:=client.Endpoint{BaseURL:a.config.SignalingURL,DeviceID:a.config.DeviceID,Token:a.config.DeviceToken}
  conn,_,err:=endpoint.Connect(ctx)
  if err!=nil {
   a.logger.Printf("P2P connection failed; retrying: %v",safeError(err))
   if !sleep(ctx,backoff) { return ctx.Err() }
   backoff=minDuration(backoff*2,30*time.Second); continue
  }
  backoff=time.Second
  a.logger.Printf("connected to Oxita P2P signaling as endpoint %s",a.config.DeviceID)
  err=a.readLoop(ctx,conn)
  _=conn.Close(websocket.StatusNormalClosure,"reconnecting")
  a.stopSessions()
  if ctx.Err()!=nil { return ctx.Err() }
  a.logger.Printf("P2P signaling disconnected; reconnecting: %v",safeError(err))
  if !sleep(ctx,backoff) { return ctx.Err() }
  backoff=minDuration(backoff*2,30*time.Second)
 }
}

func (a *Agent) readLoop(ctx context.Context,conn *websocket.Conn) error {
 for {
  _,data,err:=conn.Read(ctx); if err!=nil { return err }
  var msg client.SignalMessage
  if err=json.Unmarshal(data,&msg); err!=nil || msg.SessionID=="" { continue }
  if msg.Type=="session.request" {
   sourceID:=decodeSourceID(msg.Payload)
   state,created,allowed:=a.reserveSession(msg.SessionID,sourceID)
   if !allowed {
    sendCtx,cancel:=context.WithTimeout(ctx,2*time.Second)
    _=a.send(sendCtx,conn,client.SignalMessage{Type:"session.failed",SessionID:msg.SessionID,Payload:map[string]string{"reason":"gateway_capacity_reached"}})
    cancel()
    continue
   }
   if created { go a.serveSession(ctx,conn,msg,state) }
   continue
  }
  a.sessionsMu.Lock(); state:=a.sessions[msg.SessionID]; a.sessionsMu.Unlock()
  if state!=nil { select { case <-state.done: default: select { case state.messages<-msg: default: a.logger.Printf("dropping signaling message for overloaded session %s",msg.SessionID) } } }
 }
}

func (a *Agent) stopSessions() {
 a.sessionsMu.Lock(); defer a.sessionsMu.Unlock()
 for id,state:=range a.sessions { close(state.done); delete(a.sessions,id) }
}

func (a *Agent) serveSession(parent context.Context,conn *websocket.Conn,request client.SignalMessage,state *sessionInbox) {
 defer func(){a.sessionsMu.Lock();if a.sessions[request.SessionID]==state{delete(a.sessions,request.SessionID)};a.sessionsMu.Unlock()}()
 ctx,cancel:=context.WithCancel(parent); defer cancel()
 fail:=func(err error){a.logger.Printf("session %s failed: %v",request.SessionID,safeError(err)); c,cancelCtx:=context.WithTimeout(context.Background(),2*time.Second); defer cancelCtx(); _=a.send(c,conn,client.SignalMessage{Type:"session.failed",SessionID:request.SessionID,Payload:map[string]string{"reason":"endpoint_media_setup_failed"}})}
 iceServers:=decodeICEServers(request.Payload)
 sourceID:=decodeSourceID(request.Payload)
 sourceURL,sourceErr:=a.config.SourceURL(sourceID)
 if sourceErr!=nil { fail(sourceErr); return }
 media,err:=newRTSPMedia(ctx,sourceURL)
 if err!=nil { fail(err); return }
 defer media.Close()
	peer,err:=newWebRTCPeer(iceServers,media)
 if err!=nil { fail(err); return }
 defer peer.Close()
 peer.OnStateChange(func(state string){
  if state=="connected" || state=="failed" {
   c,cancelCtx:=context.WithTimeout(ctx,2*time.Second); defer cancelCtx()
   msgType:="session.connected"; if state=="failed" { msgType="session.failed" }
   _=a.send(c,conn,client.SignalMessage{Type:msgType,SessionID:request.SessionID,Payload:map[string]string{"state":state}})
  }
 })
 offer,err:=peer.CreateOffer(ctx)
 if err!=nil { fail(err); return }
 if err=a.send(ctx,conn,client.SignalMessage{Type:"session.offer",SessionID:request.SessionID,Payload:map[string]string{"sdp":offer}}); err!=nil { return }
 var pendingCandidates []json.RawMessage
 remoteDescriptionSet:=false
 for {
  select {
  case <-ctx.Done(): return
  case mediaErr:=<-media.Done(): if ctx.Err()==nil { fail(mediaErr) }; return
  case <-state.done: return
  case msg:=<-state.messages:
   switch msg.Type {
   case "session.answer":
    var payload struct{ SDP string `json:"sdp"` }
    raw,_:=json.Marshal(msg.Payload); if json.Unmarshal(raw,&payload)!=nil || payload.SDP=="" { continue }
    if err=peer.SetAnswer(ctx,payload.SDP); err!=nil { fail(err); return }
    remoteDescriptionSet=true
    for _,candidate:=range pendingCandidates { if err=peer.AddICECandidate(candidate); err!=nil { a.logger.Printf("invalid queued ICE candidate for session %s",request.SessionID) } }
    pendingCandidates=nil
   case "session.ice_candidate":
    var payload struct{ Candidate json.RawMessage `json:"candidate"` }
    raw,_:=json.Marshal(msg.Payload); if json.Unmarshal(raw,&payload)!=nil || len(payload.Candidate)==0 { continue }
    if !remoteDescriptionSet { pendingCandidates=append(pendingCandidates,payload.Candidate); continue }
    if err=peer.AddICECandidate(payload.Candidate); err!=nil { a.logger.Printf("invalid ICE candidate for session %s",request.SessionID) }
   case "session.close","session.failed": return
   }
  }
 }
}

func decodeSourceID(payload any) string { raw,err:=json.Marshal(payload); if err!=nil{return ""}; var value struct{ SourceID string `json:"source_id"` }; _=json.Unmarshal(raw,&value); return value.SourceID }

func decodeICEServers(payload any) []ICEServer {
 raw,err:=json.Marshal(payload); if err!=nil{return nil}
 var value struct { ICEServers []ICEServer `json:"ice_servers"` }
 _=json.Unmarshal(raw,&value); return value.ICEServers
}
type ICEServer struct { URLs []string `json:"urls"`; Username string `json:"username,omitempty"`; Credential string `json:"credential,omitempty"` }

func marshal(value any) []byte { data,err:=json.Marshal(value); if err!=nil{return []byte("{}")}; return data }
func sleep(ctx context.Context,d time.Duration)bool { timer:=time.NewTimer(d); defer timer.Stop(); select{case <-ctx.Done():return false;case <-timer.C:return true} }
func minDuration(a,b time.Duration)time.Duration { if a<b{return a};return b }
func safeError(err error)error { if err==nil{return errors.New("connection closed")}; return fmt.Errorf("%T",err) }

func(a *Agent) reserveSession(sessionID,sourceID string)(*sessionInbox,bool,bool){
 a.sessionsMu.Lock();defer a.sessionsMu.Unlock()
 if existing,ok:=a.sessions[sessionID];ok{return existing,false,true}
 sourceCount:=0;for _,active:=range a.sessions{if active.sourceID==sourceID{sourceCount++}}
 if len(a.sessions)>=a.maxConcurrentSessions || sourceCount>=a.maxConcurrentPerSource{return nil,false,false}
 state:=&sessionInbox{messages:make(chan client.SignalMessage,32),done:make(chan struct{}),sourceID:sourceID}
 a.sessions[sessionID]=state
 return state,true,true
}
