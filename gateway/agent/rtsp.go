package agent

import (
 "context"
 "errors"
 "fmt"
 "encoding/hex"
 "sync"

 "github.com/bluenviron/gortsplib/v4"
 "github.com/bluenviron/gortsplib/v4/pkg/base"
 "github.com/bluenviron/gortsplib/v4/pkg/format"
 "github.com/pion/rtp"
 "github.com/pion/webrtc/v4"
)

type rtspMedia struct {
 client *gortsplib.Client
 track *webrtc.TrackLocalStaticRTP
 mu sync.RWMutex
 closed bool
 done chan error
}

func newRTSPMedia(ctx context.Context,source string) (*rtspMedia,error) {
 u,err:=base.ParseURL(source); if err!=nil{return nil,errors.New("invalid RTSP source URL")}
 c:=&gortsplib.Client{Scheme:u.Scheme,Host:u.Host}
 if err=c.Start2(); err!=nil{return nil,fmt.Errorf("connect RTSP source: %w",err)}
 desc,_,err:=c.Describe(u); if err!=nil { c.Close(); return nil,fmt.Errorf("describe RTSP source: %w",err) }
 var h264 *format.H264
 media:=desc.FindFormat(&h264)
 if media==nil { c.Close(); return nil,errors.New("RTSP source has no H.264 video track; H.265/transcoding is not enabled in this gateway build") }
 profile:="42e01f"
 if len(h264.SPS)>=4 { profile=hex.EncodeToString(h264.SPS[1:4]) }
 track,err:=webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType:webrtc.MimeTypeH264,ClockRate:90000,SDPFmtpLine:"level-asymmetry-allowed=1;packetization-mode=1;profile-level-id="+profile},"oxita-video","oxita-gateway")
 if err!=nil { c.Close(); return nil,err }
 result:=&rtspMedia{client:c,track:track,done:make(chan error,1)}
 if _,err=c.Setup(desc.BaseURL,media,0,0); err!=nil { c.Close(); return nil,fmt.Errorf("setup RTSP video track: %w",err) }
 c.OnPacketRTP(media,h264,func(pkt *rtp.Packet){
  result.mu.RLock(); closed:=result.closed; result.mu.RUnlock()
  if !closed { _=track.WriteRTP(pkt) }
 })
 if _,err=c.Play(nil); err!=nil { c.Close(); return nil,fmt.Errorf("start RTSP playback: %w",err) }
 done:=make(chan error,1)
 go func(){waitErr:=c.Wait(); result.done<-waitErr; result.Close()}()
 go func(){select{case <-ctx.Done(): result.Close(); case <-result.done:}}()
 return result,nil
}
func (m *rtspMedia) Track() *webrtc.TrackLocalStaticRTP { return m.track }
func (m *rtspMedia) Close() { m.mu.Lock(); defer m.mu.Unlock(); if m.closed{return}; m.closed=true; m.client.Close() }

func (m *rtspMedia) Done() <-chan error { return m.done }
