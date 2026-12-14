package loyalty

import (
	"errors"
	"sync"
	"testing"
	"time"
)

var start = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func ledgerAt(now *time.Time) *Ledger {
	l := NewLedger(func() time.Time { return *now })
	l.Open("t1", "a")
	l.Open("t1", "b")
	return l
}

func balance(t *testing.T, l *Ledger, id string) int64 {
	t.Helper()
	b, err := l.GetBalance("t1", id)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAward(t *testing.T) {
	now := start
	l := ledgerAt(&now)
	if err := l.Award("t1", "a", 100, false); err != nil {
		t.Fatal(err)
	}
	if err := l.Award("t1", "a", 100, true); err != nil {
		t.Fatal(err)
	}
	if got := balance(t, l, "a"); got != 250 {
		t.Fatalf("balance %d, want 250", got)
	}
	if err := l.Award("t1", "a", 0, false); err == nil {
		t.Fatal("a zero award was accepted")
	}
	if err := l.Award("t2", "a", 10, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another tenant's account: %v", err)
	}
}

func TestTransfer(t *testing.T) {
	now := start
	l := ledgerAt(&now)
	_ = l.Award("t1", "a", 100, false)
	if err := l.Transfer("t1", "a", "b", 40, "gift", true); err != nil {
		t.Fatal(err)
	}
	if err := l.Transfer("t1", "a", "b", 10, "silent", false); err != nil {
		t.Fatal(err)
	}
	if a, b := balance(t, l, "a"), balance(t, l, "b"); a != 50 || b != 50 {
		t.Fatalf("balances %d and %d, want 50 and 50", a, b)
	}
	if ev := l.Events(); len(ev) != 1 || ev[0].Amt != 40 || ev[0].Reason != "gift" {
		t.Fatalf("events %+v", ev)
	}
	if err := l.Transfer("t1", "a", "b", 51, "too much", false); !errors.Is(err, ErrInsufficient) {
		t.Fatalf("overdraft: %v", err)
	}
}

func TestOppositeTransfersDoNotDeadlock(t *testing.T) {
	now := start
	l := ledgerAt(&now)
	_ = l.Award("t1", "a", 1000, false)
	_ = l.Award("t1", "b", 1000, false)
	var wg sync.WaitGroup
	for range 200 {
		wg.Go(func() { _ = l.Transfer("t1", "a", "b", 1, "", false) })
		wg.Go(func() { _ = l.Transfer("t1", "b", "a", 1, "", false) })
	}
	wg.Wait()
	if a, b := balance(t, l, "a"), balance(t, l, "b"); a+b != 2000 {
		t.Fatalf("points not conserved: %d + %d", a, b)
	}
}

func TestProcessDataExpiresOldPoints(t *testing.T) {
	now := start
	l := ledgerAt(&now)
	_ = l.Award("t1", "a", 100, false)
	now = start.Add(364 * 24 * time.Hour)
	_ = l.Award("t1", "b", 100, false)
	now = start.Add(366 * 24 * time.Hour)
	if n := l.ProcessData(); n != 1 {
		t.Fatalf("expired %d accounts, want 1", n)
	}
	if a, b := balance(t, l, "a"), balance(t, l, "b"); a != 0 || b != 100 {
		t.Fatalf("balances %d and %d, want 0 and 100", a, b)
	}
}
