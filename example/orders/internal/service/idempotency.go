package service

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// digest hashes parts with a length prefix on each, so different part lists
// never produce the same input: "a:b"+"c" and "a"+"b:c" differ. Keep the
// encoding stable for as long as keys are retained.
func digest(parts ...string) string {
	var b []byte
	for _, p := range parts {
		b = fmt.Appendf(b, "%d:%s|", len(p), p)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
