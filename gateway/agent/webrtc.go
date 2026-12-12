package agent

import (
 "context"
 "encoding/json"
 "errors"
 "fmt"

 "github.com/pion/webrtc/v4"
)

type webRTCPeer struct { pc *webrtc.PeerConnection; senders []*webrtc.RTPSender }

func newWebRTCPeer(servers []ICEServer,media *rtspMedia)(*webRTCPeer,error){
 var ice []webrtc.ICEServer
 for _,s:=range servers { if len(s.URLs)>0 { ice=append(ice,webrtc.ICEServer{URLs:s.URLs,Username:s.Username,Credential:s.Credential}) } }
 mediaEngine:=&webrtc.MediaEngine{}
 if err:=mediaEngine.RegisterDefaultCodecs();err!=nil{return nil,err}
 if err:=mediaEngine.RegisterCodec(webrtc.RTPCodecParameters{RTPCodecCapability:webrtc.RTPCodecCapability{MimeType:webrtc.MimeTypeH265,ClockRate:90000},PayloadType:116},webrtc.RTPCodecTypeVideo);err!=nil{return nil,err}
 api:=webrtc.NewAPI(webrtc.WithMediaEngine(mediaEngine))
 pc,err:=api.NewPeerConnection(webrtc.Configuration{ICEServers:ice});if err!=nil{return nil,err}
 result:=&webRTCPeer{pc:pc}
 addTrack:=func(track *webrtc.TrackLocalStaticRTP)error{
  if track==nil{return nil}
  sender,err:=pc.AddTrack(track);if err!=nil{return err}
  result.senders=append(result.senders,sender)
  go func(){buf:=make([]byte,1500);for{if _,_,readErr:=sender.Read(buf);readErr!=nil{return}}}()
  return nil
 }
 if err=addTrack(media.Track());err!=nil{pc.Close();return nil,err}
 if err=addTrack(media.AudioTrack());err!=nil{pc.Close();return nil,err}
 return result,nil
}
func (p *webRTCPeer) OnICECandidate(callback func(json.RawMessage)) {
 p.pc.OnICECandidate(func(candidate *webrtc.ICECandidate){if candidate==nil{return};data,err:=json.Marshal(candidate.ToJSON());if err==nil{callback(data)}})
}
func (p *webRTCPeer) CreateOffer(ctx context.Context)(string,error){
 offer,err:=p.pc.CreateOffer(nil);if err!=nil{return "",err}
 gather:=webrtc.GatheringCompletePromise(p.pc)
 if err=p.pc.SetLocalDescription(offer);err!=nil{return "",err}
 select{case <-ctx.Done():return "",ctx.Err();case <-gather:}
 local:=p.pc.LocalDescription();if local==nil{return "",errors.New("WebRTC local description was not generated")}
 return local.SDP,nil
}
func (p *webRTCPeer) SetAnswer(ctx context.Context,sdp string)error{if ctx.Err()!=nil{return ctx.Err()};return p.pc.SetRemoteDescription(webrtc.SessionDescription{Type:webrtc.SDPTypeAnswer,SDP:sdp})}
func (p *webRTCPeer) AddICECandidate(raw json.RawMessage)error{var candidate webrtc.ICECandidateInit;if err:=json.Unmarshal(raw,&candidate);err!=nil{return fmt.Errorf("decode ICE candidate: %w",err)};return p.pc.AddICECandidate(candidate)}
func (p *webRTCPeer) Close(){_=p.pc.Close()}
func (p *webRTCPeer) OnStateChange(callback func(string)){p.pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState){callback(state.String())})}
