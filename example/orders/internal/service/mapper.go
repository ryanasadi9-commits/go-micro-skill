package service

import (
	"github.com/yourorg/orders/internal/domain"
	"github.com/yourorg/orders/internal/port/inbound/commands"
)

func toDomainItems(items []commands.OrderItem) []domain.Item {
	out := make([]domain.Item, len(items))
	for i, it := range items {
		out[i] = domain.Item{SKU: it.SKU, Quantity: it.Quantity}
	}
	return out
}

func toCommandOrder(o *domain.Order) commands.Order {
	items := o.Items()
	out := commands.Order{OrderID: o.ID(), Status: string(o.Status()), Items: make([]commands.OrderItem, len(items))}
	for i, it := range items {
		out.Items[i] = commands.OrderItem{SKU: it.SKU, Quantity: it.Quantity}
	}
	return out
}
