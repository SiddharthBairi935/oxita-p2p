package agent

import (
 "errors"
 "net/url"
 "strings"
)

type Config struct {
 SignalingURL string
 DeviceID string
 DeviceToken string
 RTSPURL string
}

func (c Config) Validate() error {
 if strings.TrimSpace(c.SignalingURL)=="" || strings.TrimSpace(c.DeviceID)=="" || strings.TrimSpace(c.DeviceToken)=="" || strings.TrimSpace(c.RTSPURL)=="" {
  return errors.New("signaling URL, device ID, device token and RTSP URL are required")
 }
 u,err:=url.Parse(c.SignalingURL); if err!=nil || (u.Scheme!="http" && u.Scheme!="https" && u.Scheme!="ws" && u.Scheme!="wss") { return errors.New("signaling URL must use http(s) or ws(s)") }
 rtsp,err:=url.Parse(c.RTSPURL); if err!=nil || (rtsp.Scheme!="rtsp" && rtsp.Scheme!="rtsps") || rtsp.Host=="" { return errors.New("RTSP URL must be a valid rtsp:// or rtsps:// URL") }
 return nil
}
