package main

import (
 "context"
 "encoding/json"
 "log"
 "os"
 "os/signal"
 "syscall"

 "github.com/SiddharthBairi935/oxita-p2p/gateway/agent"
)

func main(){
 sources:=map[string]string{}
 if raw:=os.Getenv("OXITA_GATEWAY_RTSP_SOURCES"); raw!="" { if err:=json.Unmarshal([]byte(raw),&sources); err!=nil { log.Fatalf("invalid OXITA_GATEWAY_RTSP_SOURCES JSON: %v",err) } }
 cfg:=agent.Config{SignalingURL:os.Getenv("OXITA_P2P_BASE_URL"),DeviceID:os.Getenv("OXITA_P2P_DEVICE_ID"),DeviceToken:os.Getenv("OXITA_P2P_DEVICE_TOKEN"),RTSPURL:os.Getenv("OXITA_GATEWAY_RTSP_URL"),RTSPSources:sources,MaxConcurrentSessions:envPositiveInt("OXITA_GATEWAY_MAX_CONCURRENT_SESSIONS",8),MaxConcurrentPerSource:envPositiveInt("OXITA_GATEWAY_MAX_CONCURRENT_PER_SOURCE",4)}
 gateway,err:=agent.New(cfg,log.Default()); if err!=nil{log.Fatal(err)}
 ctx,stop:=signal.NotifyContext(context.Background(),os.Interrupt,syscall.SIGTERM); defer stop()
 if err=gateway.Run(ctx); err!=nil && ctx.Err()==nil { log.Fatal(err) }
}
