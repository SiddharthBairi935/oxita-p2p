package main

import (
 "context"
 "log"
 "os"
 "os/signal"
 "syscall"

 "github.com/SiddharthBairi935/oxita-p2p/gateway/agent"
)

func main(){
 cfg:=agent.Config{SignalingURL:os.Getenv("OXITA_P2P_BASE_URL"),DeviceID:os.Getenv("OXITA_P2P_DEVICE_ID"),DeviceToken:os.Getenv("OXITA_P2P_DEVICE_TOKEN"),RTSPURL:os.Getenv("OXITA_GATEWAY_RTSP_URL")}
 gateway,err:=agent.New(cfg,log.Default()); if err!=nil{log.Fatal(err)}
 ctx,stop:=signal.NotifyContext(context.Background(),os.Interrupt,syscall.SIGTERM); defer stop()
 if err=gateway.Run(ctx); err!=nil && ctx.Err()==nil { log.Fatal(err) }
}
