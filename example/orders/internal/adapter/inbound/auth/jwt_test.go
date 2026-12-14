package auth

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestJWTVerifier(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	other, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	publicDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	v := NewJWTVerifier("https://issuer.example", "orders", func(*jwt.Token) (any, error) {
		return &key.PublicKey, nil
	})

	now := time.Now()
	valid := jwt.MapClaims{
		"iss": "https://issuer.example", "aud": "orders", "sub": "alice", "tenant_id": "t1",
		"permissions": []string{"orders.place"}, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	}
	with := func(name string, value any) jwt.MapClaims {
		c := maps.Clone(valid)
		if value == nil {
			delete(c, name)
		} else {
			c[name] = value
		}
		return c
	}
	sign := func(method jwt.SigningMethod, signingKey any, c jwt.MapClaims) string {
		s, err := jwt.NewWithClaims(method, c).SignedString(signingKey)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	es256 := func(c jwt.MapClaims) string { return sign(jwt.SigningMethodES256, key, c) }

	tests := []struct {
		name  string
		token string
		want  error
	}{
		{"valid", es256(valid), nil},
		{"empty", "", ErrUnauthenticated},
		{"garbage", "not.a.jwt", ErrUnauthenticated},
		{"expired", es256(with("exp", now.Add(-time.Hour).Unix())), ErrUnauthenticated},
		{"no expiry", es256(with("exp", nil)), ErrUnauthenticated},
		{"issued in the future", es256(with("iat", now.Add(time.Hour).Unix())), ErrUnauthenticated},
		{"other issuer", es256(with("iss", "https://evil.example")), ErrUnauthenticated},
		{"other audience", es256(with("aud", "payments")), ErrUnauthenticated},
		{"no subject", es256(with("sub", nil)), ErrUnauthenticated},
		{"no tenant", es256(with("tenant_id", nil)), ErrUnauthenticated},
		{"NUL in the subject", es256(with("sub", "ali\x00ce")), ErrUnauthenticated},
		{"line break in the tenant", es256(with("tenant_id", "t1\nt2")), ErrUnauthenticated},
		{"tenant too long", es256(with("tenant_id", strings.Repeat("t", maxClaimBytes+1))), ErrUnauthenticated},
		{"signed by another key", sign(jwt.SigningMethodES256, other, valid), ErrUnauthenticated},
		{"HMAC keyed with the public key", sign(jwt.SigningMethodHS256, publicDER, valid), ErrUnauthenticated},
		{"unsigned", sign(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, valid), ErrUnauthenticated},
		{"missing permission", es256(with("permissions", []string{"orders.read"})), ErrPermissionDenied},
	}
	for _, tt := range tests {
		id, err := v.Verify(t.Context(), tt.token, "orders.place")
		if !errors.Is(err, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, err, tt.want)
		}
		if err == nil && (id.TenantID != "t1" || id.Subject != "alice") {
			t.Errorf("%s: identity %+v", tt.name, id)
		}
	}
}
