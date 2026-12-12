package p2p

import (
	"time"
	"github.com/golang-jwt/jwt/v5"
)

type EndpointType string
const (
	EndpointCamera EndpointType = "camera"
	EndpointGateway EndpointType = "gateway"
)
type Device struct {
	ID string `json:"device_id"`
	TenantID string `json:"tenant_id"`
	DisplayName string `json:"display_name"`
	EndpointType EndpointType `json:"endpoint_type"`
	CreatedAt time.Time `json:"created_at"`
}
type EnrollRequest struct {
	TenantID string `json:"tenant_id"`
	DisplayName string `json:"display_name"`
	EndpointType EndpointType `json:"endpoint_type"`
}
type EnrollResponse struct {
	Device Device `json:"device"`
	Token string `json:"device_token"`
}
type SessionGrantClaims struct {
	TenantID string `json:"tenant_id"`
	DeviceID string `json:"device_id"`
	SourceID string `json:"source_id,omitempty"`
	Scopes []string `json:"scopes"`
	jwt.RegisteredClaims
}
type CreateSessionResponse struct {
	SessionID string `json:"session_id"`
	ClientToken string `json:"client_token"`
	ExpiresAt time.Time `json:"expires_at"`
	ICEServers []ICEServer `json:"ice_servers,omitempty"`
}
type ICEServer struct {
	URLs []string `json:"urls"`
	Username string `json:"username,omitempty"`
	Credential string `json:"credential,omitempty"`
}
type SignalMessage struct {
	Type string `json:"type"`
	SessionID string `json:"session_id"`
	Payload any `json:"payload,omitempty"`
}

 
// AuditEvent contains identifiers and non-sensitive metadata only.
type AuditEvent struct {
 Action string
 ActorKind string
 ActorID string
 TenantID string
 DeviceID string
 SessionID string
 Metadata []byte
 OccurredAt time.Time
}
