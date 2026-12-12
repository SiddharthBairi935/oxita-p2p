module github.com/SiddharthBairi935/oxita-p2p/gateway

go 1.23.0

require (
 github.com/SiddharthBairi935/oxita-p2p/signaling-server v0.0.0
 github.com/bluenviron/gortsplib/v4 v4.16.2
 github.com/coder/websocket v1.8.13
 github.com/pion/rtp v1.8.21
 github.com/pion/webrtc/v4 v4.0.13
)

replace github.com/SiddharthBairi935/oxita-p2p/signaling-server => ../signaling-server
