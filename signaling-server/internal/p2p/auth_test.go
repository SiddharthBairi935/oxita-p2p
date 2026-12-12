package p2p

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func signedGrant(t *testing.T, method jwt.SigningMethod, issuer, audience string, issuedAt, expiresAt time.Time) string {
	t.Helper()
	claims := SessionGrantClaims{
		TenantID: "tenant-1",
		DeviceID: "device-1",
		Scopes: []string{"media:view"},
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer: issuer,
			Subject: "user-1",
			Audience: jwt.ClaimStrings{audience},
			IssuedAt: jwt.NewNumericDate(issuedAt),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	}
	token := jwt.NewWithClaims(method, claims)
	raw, err := token.SignedString([]byte("test-signing-key"))
	if err != nil { t.Fatal(err) }
	return raw
}

func TestParseSessionGrantAcceptsValidVMSGrant(t *testing.T) {
	now := time.Now().UTC()
	raw := signedGrant(t, jwt.SigningMethodHS256, "oxita-vms", "oxita-p2p", now, now.Add(time.Minute))
	claims, err := parseSessionGrant(raw, "test-signing-key")
	if err != nil { t.Fatalf("valid grant rejected: %v", err) }
	if claims.DeviceID != "device-1" || !hasScope(claims.Scopes, "media:view") { t.Fatalf("unexpected claims: %#v", claims) }
}

func TestParseSessionGrantRejectsWrongIssuerAudienceAndExpiredGrant(t *testing.T) {
	now := time.Now().UTC()
	cases := []struct{name, issuer, audience string; expiry time.Time}{
		{name: "wrong issuer", issuer: "other", audience: "oxita-p2p", expiry: now.Add(time.Minute)},
		{name: "wrong audience", issuer: "oxita-vms", audience: "other", expiry: now.Add(time.Minute)},
		{name: "expired", issuer: "oxita-vms", audience: "oxita-p2p", expiry: now.Add(-time.Minute)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := signedGrant(t, jwt.SigningMethodHS256, tc.issuer, tc.audience, now.Add(-time.Second), tc.expiry)
			if _, err := parseSessionGrant(raw, "test-signing-key"); err == nil { t.Fatal("invalid grant was accepted") }
		})
	}
}

func TestParseSessionGrantRejectsWrongAlgorithmAndMissingIssuedAt(t *testing.T) {
	now := time.Now().UTC()
	wrongAlgorithm := signedGrant(t, jwt.SigningMethodHS512, "oxita-vms", "oxita-p2p", now, now.Add(time.Minute))
	if _, err := parseSessionGrant(wrongAlgorithm, "test-signing-key"); err == nil { t.Fatal("HS512 grant was accepted") }

	claims := SessionGrantClaims{
		TenantID: "tenant-1", DeviceID: "device-1", Scopes: []string{"media:view"},
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer: "oxita-vms", Subject: "user-1", Audience: jwt.ClaimStrings{"oxita-p2p"},
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Minute)),
		},
	}
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("test-signing-key"))
	if err != nil { t.Fatal(err) }
	if _, err = parseSessionGrant(raw, "test-signing-key"); err == nil { t.Fatal("grant without issued-at was accepted") }
}
