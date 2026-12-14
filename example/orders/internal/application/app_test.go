package application

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/MicahParks/keyfunc/v3"
	"github.com/golang-jwt/jwt/v5"

	"github.com/yourorg/orders/configs"
)

func TestKeyfuncDefaultStartsWithoutKeys(t *testing.T) {
	// The library default, pinned here because newVerifier depends on
	// overriding it: the first fetch fails and startup still succeeds.
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer down.Close()
	if _, err := keyfunc.NewDefaultCtx(t.Context(), []string{down.URL}); err != nil {
		t.Fatalf("keyfunc's default changed, revisit newVerifier: %v", err)
	}
}

func TestNewVerifierFailsWhenKeysAreUnreachable(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer down.Close()
	if _, err := newVerifier(t.Context(), configs.Auth{Issuer: "i", Audience: "a", JWKSURL: down.URL}); err == nil {
		t.Fatal("startup must fail when the signing keys cannot be loaded")
	}
}

func TestNewVerifierUsesTheIssuersKeys(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	b64 := base64.RawURLEncoding.EncodeToString
	pub, err := key.PublicKey.Bytes() // uncompressed point: 0x04 || X || Y
	if err != nil {
		t.Fatal(err)
	}
	jwks := fmt.Sprintf(`{"keys":[{"kty":"EC","crv":"P-256","kid":"k1","alg":"ES256","use":"sig","x":%q,"y":%q}]}`,
		b64(pub[1:33]), b64(pub[33:]))
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(jwks))
	}))
	defer issuer.Close()

	v, err := newVerifier(t.Context(), configs.Auth{Issuer: issuer.URL, Audience: "orders", JWKSURL: issuer.URL})
	if err != nil {
		t.Fatal(err)
	}
	token := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{
		"iss": issuer.URL, "aud": "orders", "sub": "alice", "tenant_id": "t1",
		"permissions": []string{"orders.read"}, "exp": time.Now().Add(time.Minute).Unix(),
	})
	token.Header["kid"] = "k1"
	signed, err := token.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	id, err := v.Verify(t.Context(), signed, "orders.read")
	if err != nil || id.TenantID != "t1" || id.Subject != "alice" {
		t.Fatalf("got %+v, %v", id, err)
	}
}
