package p2p

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"github.com/golang-jwt/jwt/v5"
)
var ErrUnauthorized = errors.New("unauthorized")
func bearer(header string) string {
	const prefix = "Bearer "
	if !strings.HasPrefix(header,prefix) { return "" }
	return strings.TrimSpace(strings.TrimPrefix(header,prefix))
}
func hashToken(token string) string {
	sum:=sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
func secureEqual(a,b string) bool { return subtle.ConstantTimeCompare([]byte(a),[]byte(b))==1 }
func parseSessionGrant(raw,key string) (*SessionGrantClaims,error) {
	if raw=="" || key=="" { return nil,ErrUnauthorized }
	claims:=&SessionGrantClaims{}
	token,err:=jwt.ParseWithClaims(raw,claims,func(token *jwt.Token)(any,error){
		if token.Method!=jwt.SigningMethodHS256 { return nil,ErrUnauthorized }
		return []byte(key),nil
	},jwt.WithIssuer("oxita-vms"),jwt.WithAudience("oxita-p2p"),jwt.WithExpirationRequired(),jwt.WithIssuedAt(),jwt.WithLeeway(15*time.Second))
	if err!=nil || token==nil || !token.Valid || claims.Subject=="" || claims.TenantID=="" || claims.DeviceID=="" || claims.IssuedAt==nil { return nil,ErrUnauthorized }
	return claims,nil
}
func hasScope(scopes []string,required string) bool {
	for _,scope:=range scopes { if scope==required { return true } }
	return false
}
