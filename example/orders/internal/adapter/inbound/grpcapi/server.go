// Package grpcapi maps the OrderService RPCs to the use cases.
package grpcapi

import (
	"google.golang.org/grpc"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"

	"github.com/yourorg/common/config"
	ordersv1 "github.com/yourorg/contracts/gen/orders/v1"
	"github.com/yourorg/orders/internal/adapter/inbound/permission"
	"github.com/yourorg/orders/internal/port/inbound/commands"
	"github.com/yourorg/orders/pkg/auth"
	"github.com/yourorg/orders/pkg/grpcserver"
)

// ErrorDomain qualifies published reasons (google.rpc.ErrorInfo.domain).
const ErrorDomain = "orders.yourorg.com"

// Policies lists every RPC this server exposes. A method that is missing is
// denied, so a new RPC stays closed until someone gives it a rule. A test
// checks that every registered method has one.
func Policies() map[string]auth.Policy {
	return map[string]auth.Policy{
		ordersv1.OrderService_PlaceOrder_FullMethodName:  {Action: permission.PlaceOrder},
		ordersv1.OrderService_CancelOrder_FullMethodName: {Action: permission.CancelOrder},
		ordersv1.OrderService_GetOrder_FullMethodName:    {Action: permission.ReadOrder},
		healthpb.Health_Check_FullMethodName:             {Public: true},
		healthpb.Health_List_FullMethodName:              {Public: true},
		healthpb.Health_Watch_FullMethodName:             {Public: true},
	}
}

func NewServer(
	cfg grpcserver.Config,
	shutdown config.Shutdown,
	verifier auth.Verifier,
	orders commands.OrderCommands,
) *grpcserver.Server {
	return grpcserver.New(grpcserver.Options{
		Config:      cfg,
		Shutdown:    shutdown,
		ErrorDomain: ErrorDomain,
		Verifier:    verifier,
		Policies:    Policies(),
		Register: func(s *grpc.Server) {
			ordersv1.RegisterOrderServiceServer(s, orderServer{orders: orders})
		},
	})
}
