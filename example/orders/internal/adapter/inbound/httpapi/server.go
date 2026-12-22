// Package httpapi maps the HTTP routes to the use cases.
package httpapi

import (
	"github.com/yourorg/common/config"
	"github.com/yourorg/common/httpserver"
	"github.com/yourorg/orders/configs"
	"github.com/yourorg/orders/internal/adapter/inbound/permission"
	"github.com/yourorg/orders/internal/port/inbound/commands"
	"github.com/yourorg/orders/pkg/auth"
)

type Route struct {
	Pattern string // ServeMux pattern: "METHOD /path/{wildcard}"
	Policy  auth.Policy
	Handle  httpserver.HandlerFunc
}

// Routes is the only list of routes, so none can exist without a policy.
// api/openapi.yaml documents the same routes and access rules, and a test
// compares the two.
func Routes(health *httpserver.Health, orders commands.OrderCommands, maxBody int64) []Route {
	h := orderHandler{orders: orders, maxBody: maxBody}
	return []Route{
		{"POST /v1/orders", auth.Policy{Action: permission.PlaceOrder}, h.placeOrder},
		{"POST /v1/orders/{id}/cancel", auth.Policy{Action: permission.CancelOrder}, h.cancelOrder},
		{"GET /v1/orders/{id}", auth.Policy{Action: permission.ReadOrder}, h.getOrder},
		{"GET /livez", auth.Policy{Public: true}, health.Livez},
		{"GET /readyz", auth.Policy{Public: true}, health.Readyz},
	}
}

func NewServer(
	cfg configs.HTTP,
	shutdown config.Shutdown,
	verifier auth.Verifier,
	orders commands.OrderCommands,
) *httpserver.Server {
	health := &httpserver.Health{}
	var routes []httpserver.Route
	for _, r := range Routes(health, orders, cfg.MaxBodyBytes) {
		routes = append(routes, httpserver.Route{Pattern: r.Pattern, Handle: auth.Guard(verifier, r.Policy, r.Handle)})
	}
	return httpserver.New(httpserver.Options{
		Config:   cfg.Config,
		Shutdown: shutdown,
		Health:   health,
		Respond:  auth.Respond,
		Routes:   routes,
	})
}
