// Package billing keeps subscriptions and renews them.
package billing

import (
	"crypto/rand"
	"errors"
	"sort"
	"sync"
	"time"
)

// Plan is a product tier that customers can buy.
type Plan struct {
	Code     string
	Amount   int64 // in cents
	Interval time.Duration
}

var plans = map[string]Plan{
	"basic-monthly": {Code: "basic-monthly", Amount: 900, Interval: 30 * 24 * time.Hour},
	"pro-monthly":   {Code: "pro-monthly", Amount: 2900, Interval: 30 * 24 * time.Hour},
	"pro-yearly":    {Code: "pro-yearly", Amount: 29000, Interval: 365 * 24 * time.Hour},
}

// BillingSubscription is a user's purchase of a plan, renewed every interval
// until it is canceled.
type BillingSubscription struct {
	Id       string
	UserId   string
	Plan     string // the plan's code
	Amount   int64  // in cents, copied from the plan when the user subscribed
	Status   string // "active" or "canceled"
	RenewsAt time.Time
}

// Membership is what the HTTP API calls a subscription.
type Membership = BillingSubscription

var (
	ErrUnknownPlan = errors.New("unknown plan")
	ErrNotFound    = errors.New("subscription not found")
	ErrCanceled    = errors.New("subscription is canceled")
)

// BillingStore keeps subscriptions in memory. It is safe for concurrent use.
type BillingStore struct {
	mu   sync.Mutex
	now  func() time.Time
	subs map[string]*BillingSubscription
}

// NewBillingStore returns an empty store that reads the time from now.
func NewBillingStore(now func() time.Time) *BillingStore {
	return &BillingStore{now: now, subs: map[string]*BillingSubscription{}}
}

// CreateSub subscribes the user to the plan with the given code.
func (s *BillingStore) CreateSub(userId, plan string) (BillingSubscription, error) {
	p, ok := plans[plan]
	if !ok {
		return BillingSubscription{}, ErrUnknownPlan
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sub := &BillingSubscription{
		Id:       "sub_" + rand.Text()[:12],
		UserId:   userId,
		Plan:     p.Code,
		Amount:   p.Amount,
		Status:   "active",
		RenewsAt: s.now().Add(p.Interval).UTC(),
	}
	s.subs[sub.Id] = sub
	return *sub, nil
}

// GetPlan returns the subscription with the given ID.
func (s *BillingStore) GetPlan(id string) (BillingSubscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sub, ok := s.subs[id]
	if !ok {
		return BillingSubscription{}, ErrNotFound
	}
	return *sub, nil
}

// DeleteMembership cancels the subscription. It stays readable, and it is
// not renewed again.
func (s *BillingStore) DeleteMembership(id string) (BillingSubscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sub, ok := s.subs[id]
	if !ok {
		return BillingSubscription{}, ErrNotFound
	}
	sub.Status = "canceled"
	return *sub, nil
}

// ProcessData does the periodic work.
func (s *BillingStore) ProcessData() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	ids := make([]string, 0, len(s.subs))
	for id := range s.subs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	n := 0
	for _, id := range ids {
		sub := s.subs[id]
		if sub.Status != "active" || sub.RenewsAt.After(now) {
			continue
		}
		sub.RenewsAt = sub.RenewsAt.Add(plans[sub.Plan].Interval)
		n++
	}
	return n
}
