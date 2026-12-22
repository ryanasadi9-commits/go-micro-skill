package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/yourorg/notifications/internal/domain"
	"github.com/yourorg/notifications/internal/port/inbound/commands"
	"github.com/yourorg/notifications/internal/port/outbound/client"
	"github.com/yourorg/notifications/internal/port/outbound/repository"
)

// Limits are checked against the consumer's and the provider's settings by
// configs.Config.
type Limits struct {
	// Lease is how long a claim lasts. It must outlast one attempt, so that
	// no other worker claims a delivery while it is in hand.
	Lease time.Duration
	// ResendWithin is how long after a delivery's first send another send
	// is still safe: the provider's idempotency window, less the longest
	// send and the clocks' disagreement.
	ResendWithin time.Duration
}

// NotificationService delivers notifications at most once per event, as far
// as the recipient can tell.
type NotificationService struct {
	deliveries repository.DeliveryRepository
	mail       client.MailClient
	limits     Limits
	now        func() time.Time
}

var _ commands.NotificationCommands = (*NotificationService)(nil)

func NewNotificationService(deliveries repository.DeliveryRepository, mail client.MailClient, limits Limits,
	now func() time.Time) *NotificationService {
	return &NotificationService{deliveries: deliveries, mail: mail, limits: limits, now: now}
}

// DeliverNotification claims the delivery, sends, then records the send.
// Three mechanisms make a repeated event harmless:
//
//   - The claim stops two workers from sending at once, and the record stops
//     every later copy of the event.
//   - The provider's idempotency key covers what the record cannot: a send
//     whose outcome is unknown, or one that succeeded just before its record
//     failed. The retry sends with the same key, and the provider returns the
//     first result instead of sending again.
//   - The key covers a repeat only at the same provider and within its
//     window, so the store keeps the delivery's first send. Outside them the
//     service does not send: it fails with domain.ErrOutcomeUnknown, and an
//     operator, who can ask the provider, decides.
func (s *NotificationService) DeliverNotification(ctx context.Context, cmd commands.DeliverNotificationCommand) error {
	n := domain.Notification{
		TenantID: cmd.TenantID,
		EventID:  cmd.EventID,
		To:       cmd.To,
		Template: cmd.Template,
		Params:   cmd.Params,
	}
	if err := n.Check(); err != nil {
		return err
	}
	attempt := repository.Attempt{Provider: s.mail.Provider(n), Started: s.now()}
	claim, err := s.deliveries.Claim(ctx, n.Key(), s.limits.Lease, attempt)
	if errors.Is(err, domain.ErrAlreadyDelivered) {
		return nil // a redelivered or republished event
	}
	if err != nil {
		return err
	}
	if !s.providerWouldRecognize(claim.First, attempt) {
		return s.release(ctx, claim, domain.ErrOutcomeUnknown)
	}
	ref, err := s.mail.Send(ctx, n)
	if err != nil {
		return s.release(ctx, claim, err)
	}
	// If this fails, the retry claims again and sends with the same key.
	return s.deliveries.Complete(ctx, claim, ref)
}

// providerWouldRecognize says whether the provider would still recognize a
// send now as a repeat of the delivery's first send: the same provider,
// within its window. For a first send, it trivially would.
func (s *NotificationService) providerWouldRecognize(first, now repository.Attempt) bool {
	return first.Provider == now.Provider && now.Started.Sub(first.Started) < s.limits.ResendWithin
}

// release gives the claim up after a failure, so that the retry can start
// at once instead of waiting for the lease to run out. If the release
// fails, the lease still ends the claim, and cause stays first, so that its
// kind decides what the consumer does.
func (s *NotificationService) release(ctx context.Context, claim repository.Claim, cause error) error {
	if err := s.deliveries.Release(ctx, claim); err != nil {
		return errors.Join(cause, fmt.Errorf("release the claim: %w", err))
	}
	return cause
}
