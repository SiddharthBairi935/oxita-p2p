package agent

import (
 "errors"
 "fmt"
 "net/url"
 "strings"
)

type Config struct {
 SignalingURL string
 DeviceID string
 DeviceToken string
 RTSPURL string
 RTSPSources map[string]string
 MaxConcurrentSessions int
 MaxConcurrentPerSource int
}

func (c Config) Validate() error {
 if strings.TrimSpace(c.SignalingURL)=="" || strings.TrimSpace(c.DeviceID)=="" || strings.TrimSpace(c.DeviceToken)=="" {
  return errors.New("signaling URL, device ID and device token are required")
 }
 u,err:=url.Parse(c.SignalingURL); if err!=nil || (u.Scheme!="http" && u.Scheme!="https" && u.Scheme!="ws" && u.Scheme!="wss") { return errors.New("signaling URL must use http(s) or ws(s)") }
 if len(c.RTSPSources)==0 && strings.TrimSpace(c.RTSPURL)=="" { return errors.New("at least one RTSP source is required") }
 if strings.TrimSpace(c.RTSPURL)!="" { if err:=validateRTSPURL(c.RTSPURL); err!=nil{return err} }
 for id,raw:=range c.RTSPSources {
  if strings.TrimSpace(id)=="" { return errors.New("RTSP source IDs must not be empty") }
  if err:=validateRTSPURL(raw); err!=nil{return fmt.Errorf("invalid RTSP source %q: %w",id,err)}
 }
 return nil
}

func validateRTSPURL(raw string) error {
 rtsp,err:=url.Parse(raw); if err!=nil || (rtsp.Scheme!="rtsp" && rtsp.Scheme!="rtsps") || rtsp.Host=="" { return errors.New("RTSP source must be a valid rtsp:// or rtsps:// URL") }
 return nil
}

// SourceURL resolves only an explicitly configured camera source. A legacy
// single-source gateway accepts the empty/default source ID.
func (c Config) SourceURL(sourceID string) (string,error) {
 if len(c.RTSPSources)>0 {
  if strings.TrimSpace(sourceID)=="" { return "",errors.New("source_id is required for a multi-camera gateway") }
  value,ok:=c.RTSPSources[sourceID]; if !ok { return "",fmt.Errorf("unknown gateway source_id %q",sourceID) }
  return value,nil
 }
 if sourceID!="" && sourceID!="default" { return "",fmt.Errorf("unknown gateway source_id %q",sourceID) }
 if c.RTSPURL=="" { return "",errors.New("default RTSP source is not configured") }
 return c.RTSPURL,nil
}
