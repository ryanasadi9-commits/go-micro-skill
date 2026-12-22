// Package permission names what a caller may be allowed to do. Both
// transports take their names from here, so a name has one definition.
package permission

const (
	PlaceOrder  = "orders.place"
	CancelOrder = "orders.cancel"
	ReadOrder   = "orders.read"
)
