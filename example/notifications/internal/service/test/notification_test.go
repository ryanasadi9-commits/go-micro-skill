package service_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/yourorg/notifications/internal/service"

	"github.com/yourorg/common/errs"
	"github.com/yourorg/notifications/internal/domain"
	"github.com/yourorg/notifications/internal/port/inbound/commands"
	"github.com/yourorg/notifications/internal/port/outbound/client"
	"github.com/yourorg/notifications/internal/port/outbound/client/clienttest"
	"github.com/yourorg/notifications/internal/port/outbound/repository"
	"github.com/yourorg/notifications/internal/port/outbound/repository/repositorytest"
)

// fakeDeliveries is the in-memory repository, which keeps the port's
// contract, with the calls recorded and failures on demand.
type fakeDeliveries struct {
	*repositorytest.Memory
	mu     sync.Mutex
	calls  []string
	errFor map[string]error
}

func newFakeDeliveries() *fakeDeliveries {
	return &fakeDeliveries{Memory: repositorytest.NewMemory(), errFor: map[string]error{}}
}

func (f *fakeDeliveries) call(op string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, op)
	return f.errFor[op]
}

func (f *fakeDeliveries) Claim(
	ctx context.Context,
	key string,
	lease time.Duration,
	a repository.Attempt,
) (repository.Claim, error) {
	if err := f.call("claim"); err != nil {
		return repository.Claim{}, err
	}
	return f.Memory.Claim(ctx, key, lease, a)
}

func (f *fakeDeliveries) Complete(ctx context.Context, c repository.Claim, ref string) error {
	if err := f.call("complete"); err != nil {
		return err
	}
	return f.Memory.Complete(ctx, c, ref)
}

func (f *fakeDeliveries) Release(ctx context.Context, c repository.Claim) error {
	if err := f.call("release"); err != nil {
		return err
	}
	return f.Memory.Release(ctx, c)
}

// fakeMail honors idempotency keys; TestFakeMailKeepsTheContract runs the
// client.MailClient contract against it.
type fakeMail struct {
	mu             sync.Mutex
	provider       string // the provider's name; "mail" if empty
	messageIDByKey map[string]string
	requests       int
	messagesSent   int
	failWith       error
	loseResponse   bool
}

func (m *fakeMail) Provider(domain.Notification) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.provider == "" {
		return "mail"
	}
	return m.provider
}

func (m *fakeMail) expireKeys() { m.mu.Lock(); m.messageIDByKey = nil; m.mu.Unlock() }

func (m *fakeMail) Sent() int { m.mu.Lock(); defer m.mu.Unlock(); return m.messagesSent }
func (m *fakeMail) Refuse()   { m.mu.Lock(); m.failWith = domain.ErrMessageRejected; m.mu.Unlock() }
func (m *fakeMail) Fail()     { m.mu.Lock(); m.failWith = errs.ErrUnavailable; m.mu.Unlock() }

func (m *fakeMail) Send(_ context.Context, n domain.Notification) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests++
	if m.failWith != nil {
		return "", m.failWith
	}
	if m.messageIDByKey == nil {
		m.messageIDByKey = map[string]string{}
	}
	id, ok := m.messageIDByKey[n.Key()]
	if !ok {
		m.messagesSent++
		id = "msg-" + n.Key()
		m.messageIDByKey[n.Key()] = id
	}
	if m.loseResponse {
		return "", errs.ErrUnavailable
	}
	return id, nil
}

// limits are the production defaults: a 24-hour window, less a 10-second send
// and a minute of clock skew.
var limits = service.Limits{Lease: time.Minute, ResendWithin: 24*time.Hour - 10*time.Second - time.Minute}

func command() commands.DeliverNotificationCommand {
	return commands.DeliverNotificationCommand{
		TenantID: "t1", EventID: "evt-1", To: "ana@example.com",
		Template: "order_shipped", Params: map[string]string{"order_id": "o-1"},
	}
}

func TestDeliversOnce(t *testing.T) {
	deliveries, mail := newFakeDeliveries(), &fakeMail{}
	s := service.NewNotificationService(deliveries, mail, limits, time.Now)
	for range 3 { // the event, a redelivery and a republish
		if err := s.DeliverNotification(t.Context(), command()); err != nil {
			t.Fatal(err)
		}
	}
	// The record answers the repeats: the provider's window is not forever.
	if ref, _ := deliveries.ProviderRef("t1.evt-1"); mail.requests != 1 || ref != "msg-t1.evt-1" {
		t.Fatalf("%d provider calls, record %q", mail.requests, ref)
	}
}

func TestInvalidEventIsRejectedBeforeClaiming(t *testing.T) {
	deliveries := newFakeDeliveries()
	s := service.NewNotificationService(deliveries, &fakeMail{}, limits, time.Now)
	cmd := command()
	cmd.To = "Ana <ana@example.com>"
	if err := s.DeliverNotification(t.Context(), cmd); !errors.Is(err, domain.ErrInvalidRecipient) {
		t.Fatalf("got %v", err)
	}
	if len(deliveries.calls) != 0 {
		t.Fatalf("calls %v", deliveries.calls)
	}
}

func TestDeliveryInProgressIsRetried(t *testing.T) {
	deliveries, mail := newFakeDeliveries(), &fakeMail{}
	if _, err := deliveries.Memory.Claim(
		t.Context(),
		"t1.evt-1",
		time.Minute,
		repository.Attempt{Provider: "mail", Started: time.Now()},
	); err != nil { // another worker's claim
		t.Fatal(err)
	}
	s := service.NewNotificationService(deliveries, mail, limits, time.Now)
	err := s.DeliverNotification(t.Context(), command())
	if !errors.Is(err, domain.ErrDeliveryInProgress) || mail.messagesSent != 0 {
		t.Fatalf("got %v after %d sends", err, mail.messagesSent)
	}
}

func TestFailedSendReleasesTheClaim(t *testing.T) {
	deliveries, mail := newFakeDeliveries(), &fakeMail{failWith: domain.ErrMessageRejected}
	s := service.NewNotificationService(deliveries, mail, limits, time.Now)
	if err := s.DeliverNotification(t.Context(), command()); !errors.Is(err, domain.ErrMessageRejected) {
		t.Fatalf("got %v", err)
	}
	if deliveries.Claimed("t1.evt-1") {
		t.Fatal("the claim was kept")
	}

	// A failed release keeps the send's error first, so its kind decides.
	deliveries.errFor["release"] = errs.ErrUnavailable
	err := s.DeliverNotification(t.Context(), command())
	var e *errs.Error
	if !errors.As(err, &e) || e.Reason() != "MESSAGE_REJECTED" || !errors.Is(err, errs.ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
}

func TestUnknownOutcomeIsResentWithTheSameKey(t *testing.T) {
	deliveries, mail := newFakeDeliveries(), &fakeMail{loseResponse: true}
	s := service.NewNotificationService(deliveries, mail, limits, time.Now)
	if err := s.DeliverNotification(t.Context(), command()); !errors.Is(err, errs.ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
	mail.loseResponse = false
	if err := s.DeliverNotification(t.Context(), command()); err != nil {
		t.Fatal(err)
	}
	if ref, _ := deliveries.ProviderRef("t1.evt-1"); mail.messagesSent != 1 || ref != "msg-t1.evt-1" {
		t.Fatalf("sent %d times, record %q", mail.messagesSent, ref)
	}
}

// TestLostResponseIsNotResentAfterTheWindow is the case that sends two
// emails if the service trusts the idempotency key forever: the provider
// sends, its answer is lost, and the retry comes after the provider forgot
// the key, whatever delayed it: downtime, a long outage or a late
// republish. Inside the window the retry is safe; after it, only someone
// who can ask the provider can decide.
func TestLostResponseIsNotResentAfterTheWindow(t *testing.T) {
	t0 := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name    string
		later   time.Duration
		want    error
		wantRef string
	}{
		{"inside the window", limits.ResendWithin - time.Second, nil, "msg-t1.evt-1"},
		{"after the window", 24 * time.Hour, domain.ErrOutcomeUnknown, ""},
		{"after a week", 7 * 24 * time.Hour, domain.ErrOutcomeUnknown, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deliveries, mail := newFakeDeliveries(), &fakeMail{loseResponse: true}
			now := t0
			s := service.NewNotificationService(deliveries, mail, limits, func() time.Time { return now })
			if err := s.DeliverNotification(t.Context(), command()); !errors.Is(err, errs.ErrUnavailable) {
				t.Fatalf("the lost answer: %v", err)
			}
			mail.loseResponse = false
			if tc.later >= 24*time.Hour {
				mail.expireKeys()
			}
			now = t0.Add(tc.later)
			err := s.DeliverNotification(t.Context(), command())
			if !errors.Is(err, tc.want) {
				t.Fatalf("the retry: got %v, want %v", err, tc.want)
			}
			if ref, _ := deliveries.ProviderRef("t1.evt-1"); mail.messagesSent != 1 || ref != tc.wantRef {
				t.Fatalf("sent %d times, record %q", mail.messagesSent, ref)
			}
			if deliveries.Claimed("t1.evt-1") {
				t.Fatal("the claim was kept")
			}
		})
	}
}

// TestProviderChangeIsNotResent: the second provider does not know the
// first one's keys, so a repeat there could send a second email.
func TestProviderChangeIsNotResent(t *testing.T) {
	deliveries, mail := newFakeDeliveries(), &fakeMail{provider: "old.example.com", loseResponse: true}
	s := service.NewNotificationService(deliveries, mail, limits, time.Now)
	if err := s.DeliverNotification(t.Context(), command()); !errors.Is(err, errs.ErrUnavailable) {
		t.Fatalf("the lost answer: %v", err)
	}
	mail.provider, mail.loseResponse = "new.example.com", false
	if err := s.DeliverNotification(t.Context(), command()); !errors.Is(err, domain.ErrOutcomeUnknown) {
		t.Fatalf("got %v, want OUTCOME_UNKNOWN", err)
	}
	if mail.requests != 1 {
		t.Fatalf("%d provider calls, want 1", mail.requests)
	}
}

// TestLateFirstSendIsSent: an event that waited out a long downtime was
// never sent, so nothing can repeat. Age alone refuses nothing.
func TestLateFirstSendIsSent(t *testing.T) {
	deliveries, mail := newFakeDeliveries(), &fakeMail{}
	s := service.NewNotificationService(deliveries, mail, limits,
		func() time.Time { return time.Now().Add(30 * 24 * time.Hour) })
	if err := s.DeliverNotification(t.Context(), command()); err != nil || mail.messagesSent != 1 {
		t.Fatalf("got %v after %d sends", err, mail.messagesSent)
	}
}

// TestOperatorCanResendOnceTheProviderConfirms follows the recovery of
// docs/operations.md: the provider confirms that nothing went out, the
// operator deletes the first send's record, and the event is sent.
func TestOperatorCanResendOnceTheProviderConfirms(t *testing.T) {
	deliveries, mail := newFakeDeliveries(), &fakeMail{failWith: errs.ErrUnavailable}
	t0 := time.Now()
	now := t0
	s := service.NewNotificationService(deliveries, mail, limits, func() time.Time { return now })
	if err := s.DeliverNotification(t.Context(), command()); !errors.Is(err, errs.ErrUnavailable) {
		t.Fatalf("the outage: %v", err)
	}
	mail.failWith = nil
	now = t0.Add(48 * time.Hour)
	if err := s.DeliverNotification(t.Context(), command()); !errors.Is(err, domain.ErrOutcomeUnknown) {
		t.Fatalf("got %v, want OUTCOME_UNKNOWN", err)
	}
	deliveries.ForgetFirstSend("t1.evt-1")
	if err := s.DeliverNotification(t.Context(), command()); err != nil || mail.messagesSent != 1 {
		t.Fatalf("got %v after %d sends", err, mail.messagesSent)
	}
}

func TestFailedRecordIsRetriedWithoutResending(t *testing.T) {
	deliveries, mail := newFakeDeliveries(), &fakeMail{}
	s := service.NewNotificationService(deliveries, mail, limits, time.Now)
	deliveries.errFor["complete"] = errs.ErrUnavailable
	if err := s.DeliverNotification(t.Context(), command()); !errors.Is(err, errs.ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
	// The claim is left to its lease; here it has run out.
	deliveries.EndLeases()
	delete(deliveries.errFor, "complete")
	if err := s.DeliverNotification(t.Context(), command()); err != nil {
		t.Fatal(err)
	}
	if mail.messagesSent != 1 {
		t.Fatalf("sent %d times", mail.messagesSent)
	}
}

func TestLostClaimIsRetried(t *testing.T) {
	deliveries, mail := newFakeDeliveries(), &fakeMail{}
	s := service.NewNotificationService(deliveries, mail, limits, time.Now)
	deliveries.errFor["complete"] = domain.ErrClaimLost
	err := s.DeliverNotification(t.Context(), command())
	var e *errs.Error
	if !errors.As(err, &e) || e.Kind() != errs.Conflict {
		t.Fatalf("a lost claim must be retried, got %v", err)
	}
}

func TestFakeMailKeepsTheContract(t *testing.T) {
	clienttest.MailClient(t, func(*testing.T) (client.MailClient, clienttest.Provider) {
		m := &fakeMail{}
		return m, m
	})
}
