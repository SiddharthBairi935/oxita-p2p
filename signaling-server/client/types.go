package client

import "time"

type SignalMessage struct {
	Type string `json:"type"`
	SessionID string `json:"session_id"`
	Payload any `json:"payload,omitempty"`
}
type ICEServer struct {
	URLs []string `json:"urls"`
	Username string `json:"username,omitempty"`
	Credential string `json:"credential,omitempty"`
}
type Session struct {
	SessionID string `json:"session_id"`
	ClientToken string `json:"client_token"`
	ExpiresAt time.Time `json:"expires_at"`
	ICEServers []ICEServer `json:"ice_servers,omitempty"`
}
