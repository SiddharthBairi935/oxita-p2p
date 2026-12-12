package agent

import (
 "testing"
 "context"
 "strings"
 "time"

 "github.com/pion/rtp"
 "github.com/pion/webrtc/v4"
)

// This exercises actual SDP/ICE negotiation and RTP delivery over loopback.
// TURN/NAT behavior still requires external network tests.
func TestWebRTCLoopbackDeliversH264RTP(t *testing.T) {
 pc1,err:=webrtc.NewPeerConnection(webrtc.Configuration{});if err!=nil{t.Fatal(err)}
 defer pc1.Close()
 pc2,err:=webrtc.NewPeerConnection(webrtc.Configuration{});if err!=nil{t.Fatal(err)}
 defer pc2.Close()
 received:=make(chan *webrtc.TrackRemote,1)
 connected:=make(chan struct{},1)
 pc1.OnConnectionStateChange(func(state webrtc.PeerConnectionState){if state==webrtc.PeerConnectionStateConnected{select{case connected<-struct{}{}:default:}}})
 pc2.OnTrack(func(track *webrtc.TrackRemote,_ *webrtc.RTPReceiver){select{case received<-track:default:}})
 track,err:=webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType:webrtc.MimeTypeH264,ClockRate:90000,SDPFmtpLine:"level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f"},"video","loopback")
 if err!=nil{t.Fatal(err)}
 sender,err:=pc1.AddTrack(track);if err!=nil{t.Fatal(err)}
 go func(){buf:=make([]byte,1500);for{if _,_,readErr:=sender.Read(buf);readErr!=nil{return}}}()
 offer,err:=pc1.CreateOffer(nil);if err!=nil{t.Fatal(err)}
 gather1:=webrtc.GatheringCompletePromise(pc1)
 if err=pc1.SetLocalDescription(offer);err!=nil{t.Fatal(err)}
 select{case <-gather1:case <-time.After(10*time.Second):t.Fatal("offer ICE gathering timed out")}
 if err=pc2.SetRemoteDescription(*pc1.LocalDescription());err!=nil{t.Fatal(err)}
 answer,err:=pc2.CreateAnswer(nil);if err!=nil{t.Fatal(err)}
 gather2:=webrtc.GatheringCompletePromise(pc2)
 if err=pc2.SetLocalDescription(answer);err!=nil{t.Fatal(err)}
 select{case <-gather2:case <-time.After(10*time.Second):t.Fatal("answer ICE gathering timed out")}
 if err=pc1.SetRemoteDescription(*pc2.LocalDescription());err!=nil{t.Fatal(err)}
 select{case <-connected:case <-time.After(10*time.Second):t.Fatal("ICE connection did not become connected")}
 packet:=&rtp.Packet{Header:rtp.Header{Version:2,PayloadType:96,SequenceNumber:1,Timestamp:90000,SSRC:12345},Payload:[]byte{0x65,0x88,0x84}}
 for i:=0;i<10;i++{
  packet.SequenceNumber=uint16(i+1)
  if err=track.WriteRTP(packet);err!=nil{t.Fatalf("write RTP: %v",err)}
  time.Sleep(20*time.Millisecond)
 }
 var remote *webrtc.TrackRemote
 select{case remote=<-received:case <-time.After(10*time.Second):t.Fatal("remote H264 track was not announced")}
 read:=make(chan error,1)
 go func(){_,_,readErr:=remote.ReadRTP();read<-readErr}()
 select{case err=<-read:if err!=nil{t.Fatalf("RTP receive failed: %v",err)};case <-time.After(5*time.Second):t.Fatal("timed out waiting for H264 RTP packet")}
}

func TestGatewayOfferAdvertisesH265AndOpus(t *testing.T) {
 video,err:=webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType:webrtc.MimeTypeH265,ClockRate:90000},"video","test")
 if err!=nil{t.Fatal(err)}
 audio,err:=webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType:webrtc.MimeTypeOpus,ClockRate:48000,Channels:2},"audio","test")
 if err!=nil{t.Fatal(err)}
 media:=&rtspMedia{videoTrack:video,audioTrack:audio}
 peer,err:=newWebRTCPeer(nil,media);if err!=nil{t.Fatal(err)};defer peer.Close()
 offer,err:=peer.CreateOffer(context.Background());if err!=nil{t.Fatal(err)}
 if !strings.Contains(offer,"H265") { t.Fatal("offer does not advertise H.265") }
 if !strings.Contains(offer,"opus/48000/2") { t.Fatal("offer does not advertise Opus audio") }
}
