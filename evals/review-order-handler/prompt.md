---
tags: [skill-creator, review]
max_turns: 30
timeout_seconds: 600
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

Can you review this handler before I merge it? It's part of our orders service (Go, pgx, net/http). I'm mostly worried about correctness and security.

```go
type createOrderRequest struct {
	TenantID   string `json:"tenant_id"`
	CustomerID string `json:"customer_id"`
	Email      string `json:"email"`
	Items      []struct {
		SKU      string `json:"sku"`
		Quantity int    `json:"quantity"`
	} `json:"items"`
}

func (s *Server) createOrder(w http.ResponseWriter, r *http.Request) {
	var req createOrderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	slog.Info("creating order", "tenant", req.TenantID, "customer", req.CustomerID, "email", req.Email)

	id := uuid.NewString()
	_, err := s.db.Exec(context.Background(),
		"INSERT INTO orders (id, tenant_id, customer_id, email) VALUES ('"+id+"', '"+req.TenantID+"', '"+req.CustomerID+"', '"+req.Email+"')")
	if err != nil {
		http.Error(w, "could not create order: "+err.Error(), http.StatusInternalServerError)
		return
	}
	for _, item := range req.Items {
		if _, err := s.db.Exec(context.Background(),
			"INSERT INTO order_items (order_id, sku, quantity) VALUES ($1, $2, $3)", id, item.SKU, item.Quantity); err != nil {
			http.Error(w, "could not add item: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]string{"id": id})
}
```
