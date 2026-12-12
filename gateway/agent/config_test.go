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
func TestMultiCameraSourceRouting(t *testing.T) {
 cfg:=Config{SignalingURL:"https://p2p.example",DeviceID:"gateway-1",DeviceToken:"secret",RTSPSources:map[string]string{"front":"rtsp://10.0.0.10/live","rear":"rtsps://10.0.0.11/live"}}
 if err:=cfg.Validate(); err!=nil { t.Fatalf("valid multi-source config rejected: %v",err) }
 if got,err:=cfg.SourceURL("front"); err!=nil || got!="rtsp://10.0.0.10/live" { t.Fatalf("front source=%q err=%v",got,err) }
 if _,err:=cfg.SourceURL("missing"); err==nil { t.Fatal("unknown source was accepted") }
 if _,err:=cfg.SourceURL(""); err==nil { t.Fatal("missing source ID was accepted for multi-source gateway") }
}
func TestLegacySingleSourceUsesDefaultRoute(t *testing.T) {
 cfg:=Config{RTSPURL:"rtsp://camera.local/live"}
 for _,id:=range []string{"","default"} { if got,err:=cfg.SourceURL(id); err!=nil || got!=cfg.RTSPURL { t.Fatalf("source %q: got=%q err=%v",id,got,err) } }
 if _,err:=cfg.SourceURL("other"); err==nil { t.Fatal("non-default route accepted for single-source gateway") }
}

func TestDecodeSourceIDFromSessionRequest(t *testing.T) {
 payload:=map[string]any{"source_id":"front-door"}
 if got:=decodeSourceID(payload); got!="front-door" { t.Fatalf("source_id=%q, want front-door",got) }
 if got:=decodeSourceID(map[string]any{}); got!="" { t.Fatalf("missing source_id=%q, want empty",got) }
}

func TestGatewayCapacityDefaultsAndBounds(t *testing.T) {
 cfg:=Config{SignalingURL:"https://p2p.example",DeviceID:"gateway-1",DeviceToken:"secret",RTSPURL:"rtsp://camera.local/live"}
 agent,err:=New(cfg,nil);if err!=nil{t.Fatal(err)}
 if agent.maxConcurrentSessions!=8 || agent.maxConcurrentPerSource!=4 { t.Fatalf("capacity defaults total=%d perSource=%d",agent.maxConcurrentSessions,agent.maxConcurrentPerSource) }
 cfg.MaxConcurrentSessions=3;cfg.MaxConcurrentPerSource=2
 agent,err=New(cfg,nil);if err!=nil{t.Fatal(err)}
 if agent.maxConcurrentSessions!=3 || agent.maxConcurrentPerSource!=2 { t.Fatalf("capacity config total=%d perSource=%d",agent.maxConcurrentSessions,agent.maxConcurrentPerSource) }
}
