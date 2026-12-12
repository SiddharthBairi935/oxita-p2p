package agent

import (
 "context"
 "encoding/base64"
 "encoding/hex"
 "errors"
 "fmt"
 "sync"

 "github.com/bluenviron/gortsplib/v4"
 "github.com/bluenviron/gortsplib/v4/pkg/base"
 "github.com/bluenviron/gortsplib/v4/pkg/format"
 "github.com/pion/rtp"
 "github.com/pion/webrtc/v4"
)

type rtspMedia struct {
 client *gortsplib.Client
 videoTrack *webrtc.TrackLocalStaticRTP
 audioTrack *webrtc.TrackLocalStaticRTP
 mu sync.RWMutex
 closed bool
 done chan error
}

func newRTSPMedia(ctx context.Context,source string) (*rtspMedia,error) {
 u,err:=base.ParseURL(source); if err!=nil{return nil,errors.New("invalid RTSP source URL")}
 c:=&gortsplib.Client{Scheme:u.Scheme,Host:u.Host}
 if err=c.Start2(); err!=nil{return nil,fmt.Errorf("connect RTSP source: %w",err)}
 desc,_,err:=c.Describe(u); if err!=nil { c.Close(); return nil,fmt.Errorf("describe RTSP source: %w",err) }
 result:=&rtspMedia{client:c,done:make(chan error,1)}
 var videoMedia *descriptionMedia
 _=videoMedia
 var h264 *format.H264
 videoSection:=desc.FindFormat(&h264)
 var videoCapability webrtc.RTPCodecCapability
 if videoSection!=nil {
  profile:="42e01f"; if len(h264.SPS)>=4 { profile=hex.EncodeToString(h264.SPS[1:4]) }
  videoCapability=webrtc.RTPCodecCapability{MimeType:webrtc.MimeTypeH264,ClockRate:90000,SDPFmtpLine:"level-asymmetry-allowed=1;packetization-mode=1;profile-level-id="+profile}
 } else {
  var h265 *format.H265
  videoSection=desc.FindFormat(&h265)
  if videoSection==nil { c.Close(); return nil,errors.New("RTSP source has no H.264 or H.265 video track") }
  vps,sps,pps:=h265.SafeParams()
  fmtp:=""
  if len(vps)>0 { fmtp="sprop-vps="+base64.StdEncoding.EncodeToString(vps) }
  if len(sps)>0 { if fmtp!=""{fmtp+=";"};fmtp+="sprop-sps="+base64.StdEncoding.EncodeToString(sps) }
  if len(pps)>0 { if fmtp!=""{fmtp+=";"};fmtp+="sprop-pps="+base64.StdEncoding.EncodeToString(pps) }
  videoCapability=webrtc.RTPCodecCapability{MimeType:webrtc.MimeTypeH265,ClockRate:90000,SDPFmtpLine:fmtp}
 }
 result.videoTrack,err=webrtc.NewTrackLocalStaticRTP(videoCapability,"oxita-video","oxita-gateway")
 if err!=nil { c.Close(); return nil,err }
 if _,err=c.Setup(desc.BaseURL,videoSection,0,0);err!=nil{c.Close();return nil,fmt.Errorf("setup RTSP video track: %w",err)}
 if h264!=nil {
  c.OnPacketRTP(videoSection,h264,func(pkt *rtp.Packet){result.write(result.videoTrack,pkt)})
 } else {
  var h265 *format.H265
  videoSection.FindFormat(&h265)
  c.OnPacketRTP(videoSection,h265,func(pkt *rtp.Packet){result.write(result.videoTrack,pkt)})
 }

 // Bridge browser-friendly RTP audio codecs without transcoding. Unsupported
 // camera audio codecs are skipped while video remains available.
 var opus *format.Opus
 audioSection:=desc.FindFormat(&opus)
 var audioCapability webrtc.RTPCodecCapability
 if audioSection!=nil {
  audioCapability=webrtc.RTPCodecCapability{MimeType:webrtc.MimeTypeOpus,ClockRate:48000,Channels:2}
 } else {
  var g711 *format.G711
  audioSection=desc.FindFormat(&g711)
  if audioSection!=nil {
   mime:=webrtc.MimeTypePCMA;if g711.MULaw{mime=webrtc.MimeTypePCMU}
   audioCapability=webrtc.RTPCodecCapability{MimeType:mime,ClockRate:uint32(g711.SampleRate),Channels:uint16(g711.ChannelCount)}
  } else {
   var g722 *format.G722
   audioSection=desc.FindFormat(&g722)
   if audioSection!=nil { audioCapability=webrtc.RTPCodecCapability{MimeType:webrtc.MimeTypeG722,ClockRate:8000} }
  }
 }
 if audioSection!=nil {
  result.audioTrack,err=webrtc.NewTrackLocalStaticRTP(audioCapability,"oxita-audio","oxita-gateway")
  if err!=nil { c.Close();return nil,fmt.Errorf("create audio track: %w",err) }
  if _,err=c.Setup(desc.BaseURL,audioSection,0,0);err!=nil{c.Close();return nil,fmt.Errorf("setup RTSP audio track: %w",err)}
  if opus!=nil { c.OnPacketRTP(audioSection,opus,func(pkt *rtp.Packet){result.write(result.audioTrack,pkt)}) } else {
   var g711 *format.G711
   if audioSection.FindFormat(&g711)!=nil { c.OnPacketRTP(audioSection,g711,func(pkt *rtp.Packet){result.write(result.audioTrack,pkt)}) } else {
    var g722 *format.G722
    audioSection.FindFormat(&g722)
    c.OnPacketRTP(audioSection,g722,func(pkt *rtp.Packet){result.write(result.audioTrack,pkt)})
   }
  }
 }
 if _,err=c.Play(nil);err!=nil{c.Close();return nil,fmt.Errorf("start RTSP playback: %w",err)}
 go func(){waitErr:=c.Wait();result.done<-waitErr;result.Close()}()
 return result,nil
}
func(m *rtspMedia) write(track *webrtc.TrackLocalStaticRTP,pkt *rtp.Packet){
 m.mu.RLock();closed:=m.closed;m.mu.RUnlock()
 if !closed && track!=nil { _=track.WriteRTP(pkt) }
}
func(m *rtspMedia) Track()*webrtc.TrackLocalStaticRTP{return m.videoTrack}
func(m *rtspMedia) AudioTrack()*webrtc.TrackLocalStaticRTP{return m.audioTrack}
func(m *rtspMedia) Close(){m.mu.Lock();defer m.mu.Unlock();if m.closed{return};m.closed=true;m.client.Close()}
func(m *rtspMedia) Done()<-chan error{return m.done}
