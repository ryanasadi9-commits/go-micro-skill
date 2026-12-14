package service

import "github.com/yourorg/orders/internal/port/inbound/commands"

var _ commands.OrderCommands = (*OrderService)(nil)
