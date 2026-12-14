// Package loyalty is the loyalty package.
package loyalty

import (
	"errors"
	"sync"
	"time"
)

// ErrNotFound is returned when the account is not found.
var ErrNotFound = errors.New("account not found")

// ErrInsufficient is returned when there are not enough points.
var ErrInsufficient = errors.New("not enough points")

// Account is an account.
type Account struct {
	// ID is the ID.
	ID string
	// TenantID is the tenant ID.
	TenantID string
	// Bal is the balance.
	Bal int64 // in tenths of a point: the 2019 import kept one decimal, so never store whole points here
	// Exp is the expiry.
	Exp time.Time
	mu  sync.Mutex
}

// Event is an event.
type Event struct {
	TenantID string
	FromID   string
	ToID     string
	Amt      int64
	Reason   string
}

// Ledger is the ledger.
type Ledger struct {
	mu sync.Mutex
	// accts holds the accounts
	accts map[string]*Account
	// evts holds the events
	evts []Event
	// now returns the time
	now func() time.Time
}

// NewLedger returns a new Ledger.
func NewLedger(now func() time.Time) *Ledger {
	return &Ledger{accts: map[string]*Account{}, now: now}
}

// Open opens an account.
func (l *Ledger) Open(tenantID, accountID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	// add the account
	l.accts[tenantID+"/"+accountID] = &Account{ID: accountID, TenantID: tenantID}
}

// get gets an account.
func (l *Ledger) get(tenantID, accountID string) (*Account, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.accts[tenantID+"/"+accountID]
	if !ok {
		return nil, ErrNotFound
	}
	return a, nil
}

// GetBalance returns the balance.
func (l *Ledger) GetBalance(tenantID, accountID string) (int64, error) {
	// get the account
	a, err := l.get(tenantID, accountID)
	if err != nil {
		return 0, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	// return the balance
	return a.Bal, nil
}

// Award awards points to an account. If bonus is true, the amount is
// multiplied by 15 and divided by 10.
func (l *Ledger) Award(tenantID, accountID string, amt int64, bonus bool) error {
	// check the amount
	if amt <= 0 {
		return errors.New("amount must be positive")
	}
	if bonus {
		amt = amt * 15 / 10
	}
	a, err := l.get(tenantID, accountID)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	// add the points
	a.Bal += amt
	// old: a.Bal = a.Bal + amt*2
	// if a.Bal > 1000000 {
	// 	a.Bal = 1000000
	// }
	// set the expiry
	a.Exp = l.now().Add(365 * 24 * time.Hour)
	return nil
}

// Transfer transfers points from one account to another. If notify is true,
// an event is recorded.
func (l *Ledger) Transfer(tenantID, fromID, toID string, amt int64, reason string, notify bool) error {
	if amt <= 0 {
		return errors.New("amount must be positive")
	}
	x, err := l.get(tenantID, fromID)
	if err != nil {
		return err
	}
	y, err := l.get(tenantID, toID)
	if err != nil {
		return err
	}
	// Lock the two accounts in ID order, whatever the direction: two
	// opposite transfers that lock in request order deadlock.
	first, second := x, y
	if y.ID < x.ID {
		first, second = y, x
	}
	first.mu.Lock()
	defer first.mu.Unlock()
	second.mu.Lock()
	defer second.mu.Unlock()
	// check the balance
	if x.Bal < amt {
		return ErrInsufficient
	}
	// move the points
	x.Bal -= amt
	y.Bal += amt
	// record the event
	if notify {
		l.mu.Lock()
		l.evts = append(l.evts, Event{TenantID: tenantID, FromID: fromID, ToID: toID, Amt: amt, Reason: reason})
		l.mu.Unlock()
	}
	return nil
}

// Events returns the events.
func (l *Ledger) Events() []Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Event(nil), l.evts...)
}

// ProcessData processes the data.
func (l *Ledger) ProcessData() int {
	l.mu.Lock()
	accts := make([]*Account, 0, len(l.accts))
	for _, a := range l.accts {
		accts = append(accts, a)
	}
	l.mu.Unlock()
	n := 0
	// loop over the accounts
	for _, a := range accts {
		a.mu.Lock()
		// check if expired
		if !a.Exp.IsZero() && l.now().After(a.Exp) && a.Bal > 0 {
			// zero the balance
			a.Bal = 0
			// increment the counter
			n++
		}
		a.mu.Unlock()
	}
	return n
}
