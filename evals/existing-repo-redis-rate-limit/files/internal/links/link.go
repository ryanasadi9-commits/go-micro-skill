// Package links holds short links and their storage.
package links

import (
	"errors"
	"net/url"
	"time"
)

var (
	ErrNotFound   = errors.New("link not found")
	ErrCodeTaken  = errors.New("code already taken")
	ErrInvalidURL = errors.New("url must be an absolute http or https URL of at most 2048 bytes")
)

// Link is a short code that redirects to URL.
type Link struct {
	Code      string    `json:"code"`
	URL       string    `json:"url"`
	Partner   string    `json:"partner"`
	CreatedAt time.Time `json:"created_at"`
}

const maxURLBytes = 2048

// ValidURL reports whether raw may be the target of a link.
func ValidURL(raw string) bool {
	if len(raw) == 0 || len(raw) > maxURLBytes {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}
