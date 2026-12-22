package auth

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/MicahParks/keyfunc/v3"
	"github.com/golang-jwt/jwt/v5"
)

// JWTVerifier verifies bearer JWTs from one trusted issuer. The tenant_id
// and permissions claim names are examples: use your issuer's.
type JWTVerifier struct {
	keys   jwt.Keyfunc
	parser *jwt.Parser
}

// NewJWTVerifier returns a verifier that accepts only asymmetric
// signatures, requires an expiry and checks the issuer and audience. keys
// resolves the signing key, normally from a cached JWKS.
func NewJWTVerifier(issuer, audience string, keys jwt.Keyfunc) *JWTVerifier {
	return &JWTVerifier{
		keys: keys,
		parser: jwt.NewParser(
			jwt.WithValidMethods(SigningMethods()),
			jwt.WithIssuer(issuer),
			jwt.WithAudience(audience),
			jwt.WithExpirationRequired(),
			jwt.WithIssuedAt(),
			jwt.WithLeeway(30*time.Second),
		),
	}
}

// NewJWKSVerifier verifies with the signing keys of the issuer's JWKS, which it
// refreshes in the background until ctx ends. It fails if the keys cannot be
// loaded now: keyfunc by default starts anyway, and every request would then
// fail as unauthenticated.
func NewJWKSVerifier(ctx context.Context, issuer, audience, jwksURL string) (*JWTVerifier, error) {
	failFast := false
	keys, err := keyfunc.NewDefaultOverrideCtx(ctx, []string{jwksURL}, keyfunc.Override{
		NoErrorReturnFirstHTTPReq: &failFast,
	})
	if err != nil {
		return nil, fmt.Errorf("load token signing keys: %w", err)
	}
	return NewJWTVerifier(issuer, audience, keys.Keyfunc), nil
}

// SigningMethods are the accepted signature algorithms: asymmetric only,
// so nothing that verifies tokens can also sign them.
func SigningMethods() []string { return []string{"RS256", "PS256", "ES256", "EdDSA"} }

// Claims are what the verifier reads from a token.
type Claims struct {
	jwt.RegisteredClaims
	TenantID    string   `json:"tenant_id"`
	Permissions []string `json:"permissions"`
}

func (v *JWTVerifier) Verify(_ context.Context, credential, action string) (Identity, error) {
	if credential == "" {
		return Identity{}, ErrUnauthenticated
	}
	var c Claims
	if _, err := v.parser.ParseWithClaims(credential, &c, v.keys); err != nil {
		return Identity{}, ErrUnauthenticated
	}
	if !validClaim(c.Subject) || !validClaim(c.TenantID) {
		return Identity{}, ErrUnauthenticated
	}
	if !slices.Contains(c.Permissions, action) {
		return Identity{}, ErrPermissionDenied
	}
	return Identity{TenantID: c.TenantID, Subject: c.Subject}, nil
}

const MaxClaimBytes = 255

// validClaim accepts 1 to MaxClaimBytes bytes of UTF-8 without control
// characters. The form of a subject varies by issuer, so it is not
// allowlisted, but the claims become SQL parameters: PostgreSQL rejects NUL
// and invalid UTF-8 in text, which would turn a bad token into a server
// error instead of a 401.
func validClaim(s string) bool {
	return s != "" && len(s) <= MaxClaimBytes && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}
