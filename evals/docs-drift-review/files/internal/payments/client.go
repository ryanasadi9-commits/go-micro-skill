// Package payments calls the payment provider's API.
package payments

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"example.com/orders/internal/order"
)

// AuthorizePath is the provider's endpoint that authorizes an amount.
const AuthorizePath = "/v2/authorizations"

// Client implements order.Payments.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// Authorize asks the provider to authorize the order, with the order ID as
// the idempotency key.
func (c Client) Authorize(ctx context.Context, orderID string, items []order.Item) error {
	body, err := json.Marshal(map[string]any{"reference": orderID, "items": items})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+AuthorizePath, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Idempotency-Key", orderID)
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		return fmt.Errorf("authorize: status %d", res.StatusCode)
	}
	return nil
}
