package agent

import "testing"

func TestConfigRequiresEndpointAndRTSPSource(t *testing.T) {
 if (Config{}).Validate()==nil { t.Fatal("expected incomplete config to fail") }
 cfg:=Config{SignalingURL:"https://p2p.example",DeviceID:"device-1",DeviceToken:"secret",RTSPURL:"rtsp://camera.local/live"}
 if err:=cfg.Validate(); err!=nil { t.Fatalf("valid config rejected: %v",err) }
}
func TestConfigRejectsUnsupportedSchemes(t *testing.T) {
 cfg:=Config{SignalingURL:"ftp://p2p.example",DeviceID:"device-1",DeviceToken:"secret",RTSPURL:"http://camera.local/live"}
 if err:=cfg.Validate(); err==nil { t.Fatal("expected unsupported schemes to fail") }
}
