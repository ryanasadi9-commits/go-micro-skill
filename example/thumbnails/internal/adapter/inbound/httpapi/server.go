// Package httpapi verifies no credentials: the service keeps no data and acts
// for no one, so every route is public to whatever can reach it. The network
// policy lets only the API gateway reach it, and the gateway authenticates
// callers and limits their rate. If anything else must call the service, add a
// verifier first, as in the orders example.
package httpapi

import (
	"github.com/yourorg/common/config"
	"github.com/yourorg/common/httpserver"
	"github.com/yourorg/thumbnails/configs"
	"github.com/yourorg/thumbnails/internal/port/inbound/commands"
)

// Routes is the only list of routes, and every one is public (see the trust
// boundary above). api/openapi.yaml documents the same routes, and a test
// compares the two.
func Routes(health *httpserver.Health, thumbnails commands.ThumbnailCommands, maxBody int64) []httpserver.Route {
	h := thumbnailHandler{thumbnails: thumbnails, maxBody: maxBody}
	return []httpserver.Route{
		{Pattern: "POST /v1/thumbnails", Handle: h.makeThumbnail},
		{Pattern: "GET /livez", Handle: health.Livez},
		{Pattern: "GET /readyz", Handle: health.Readyz},
	}
}

func NewServer(cfg configs.HTTP, shutdown config.Shutdown, thumbnails commands.ThumbnailCommands) *httpserver.Server {
	health := &httpserver.Health{}
	return httpserver.New(httpserver.Options{
		Config:   cfg.Config,
		Shutdown: shutdown,
		Health:   health,
		Routes:   Routes(health, thumbnails, cfg.MaxBodyBytes),
	})
}
