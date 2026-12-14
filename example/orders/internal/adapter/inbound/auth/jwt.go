package auth

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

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
			jwt.WithValidMethods(signingMethods),
			jwt.WithIssuer(issuer),
			jwt.WithAudience(audience),
			jwt.WithExpirationRequired(),
			jwt.WithIssuedAt(),
			jwt.WithLeeway(30*time.Second),
		),
	}
}

// signingMethods are the accepted signature algorithms: asymmetric only,
// so nothing that verifies tokens can also sign them.
var signingMethods = []string{"RS256", "PS256", "ES256", "EdDSA"}

type claims struct {
	jwt.RegisteredClaims
	TenantID    string   `json:"tenant_id"`
	Permissions []string `json:"permissions"`
}

func (v *JWTVerifier) Verify(_ context.Context, credential, action string) (Identity, error) {
	if credential == "" {
		return Identity{}, ErrUnauthenticated
	}
	var c claims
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

const maxClaimBytes = 255

// validClaim accepts 1 to maxClaimBytes bytes of UTF-8 without control
// characters. The form of a subject varies by issuer, so it is not
// allowlisted, but the claims become SQL parameters: PostgreSQL rejects NUL
// and invalid UTF-8 in text, which would turn a bad token into a server
// error instead of a 401.
func validClaim(s string) bool {
	return s != "" && len(s) <= maxClaimBytes && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}
