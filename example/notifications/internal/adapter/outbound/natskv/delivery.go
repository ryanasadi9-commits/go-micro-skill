// Package natskv stores delivery claims and records in a NATS JetStream
// key-value bucket. A claim is a key created with a TTL, so the server ends
// it if its worker dies; completing it replaces it with a record that has
// no TTL of its own and lives as long as the bucket retains keys. A second
// key keeps the delivery's first send, which must outlive every claim.
package natskv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/yourorg/common/errs"
	"github.com/yourorg/notifications/configs"
	"github.com/yourorg/notifications/internal/domain"
	"github.com/yourorg/notifications/internal/port/outbound/repository"
)

type DeliveryRepository struct {
	kv jetstream.KeyValue
}

var _ repository.DeliveryRepository = (*DeliveryRepository)(nil)

// NewDeliveryRepository creates the bucket, or updates its settings. The
// bucket is this service's own data, like a table: no other service writes
// it.
func NewDeliveryRepository(
	ctx context.Context,
	js jetstream.JetStream,
	cfg configs.Delivery,
) (*DeliveryRepository, error) {
	kv, err := js.CreateOrUpdateKeyValue(ctx, jetstream.KeyValueConfig{
		Bucket:   cfg.Bucket,
		History:  1,
		TTL:      cfg.Retain, // removes records, and stray release markers, after this
		Storage:  jetstream.FileStorage,
		Replicas: cfg.Replicas,
		// Setting it allows a TTL per key, which claims need. It is how long
		// the marker of an expired key stays visible to watchers.
		LimitMarkerTTL: time.Minute,
	})
	if err != nil {
		return nil, fmt.Errorf("create delivery bucket %s: %w", cfg.Bucket, err)
	}
	return &DeliveryRepository{kv: kv}, nil
}

const (
	StatusSending = "SENDING"
	StatusSent    = "SENT"
)

type entry struct {
	Status      string `json:"status"`
	ProviderRef string `json:"provider_ref,omitempty"`
}

// FirstSendSuffix ends the key of a delivery's first send, such as
// "acme.evt-1.first". IDs exclude '.', so no delivery key ends with it.
const FirstSendSuffix = ".first"

type firstSend struct {
	Provider string    `json:"provider"`
	Started  time.Time `json:"started"`
}

// Claim relies on Create, which fails while a claim or a record holds the key.
func (r *DeliveryRepository) Claim(
	ctx context.Context,
	key string,
	lease time.Duration,
	attempt repository.Attempt,
) (repository.Claim, error) {
	revision, err := r.createClaimKey(ctx, key, lease)
	if err != nil {
		return repository.Claim{}, err
	}
	c := repository.Claim{Key: key, Revision: revision}
	if c.First, err = r.recordFirstSend(ctx, key, attempt); err != nil {
		if rerr := r.Release(ctx, c); rerr != nil {
			err = errors.Join(err, rerr)
		}
		return repository.Claim{}, err
	}
	return c, nil
}

func (r *DeliveryRepository) createClaimKey(ctx context.Context, key string, lease time.Duration) (uint64, error) {
	value, err := json.Marshal(entry{Status: StatusSending})
	if err != nil {
		return 0, fmt.Errorf("encode claim: %w", err)
	}
	revision, err := r.kv.Create(ctx, key, value, jetstream.KeyTTL(lease))
	if err == nil {
		return revision, nil
	}
	if !errors.Is(err, jetstream.ErrKeyExists) {
		return 0, fmt.Errorf("%w: claim delivery: %w", errs.ErrUnavailable, err)
	}
	current, err := r.kv.Get(ctx, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return 0, domain.ErrDeliveryInProgress // the claim ended just now: retry
	}
	if err != nil {
		return 0, fmt.Errorf("%w: read delivery: %w", errs.ErrUnavailable, err)
	}
	var e entry
	if err := json.Unmarshal(current.Value(), &e); err != nil {
		return 0, fmt.Errorf("decode delivery: %w", err)
	}
	if e.Status == StatusSent {
		return 0, domain.ErrAlreadyDelivered
	}
	return 0, domain.ErrDeliveryInProgress
}

// The first send's key has no TTL of its own, so it outlives claims until the
// bucket's retention removes it.
func (r *DeliveryRepository) recordFirstSend(
	ctx context.Context,
	key string,
	attempt repository.Attempt,
) (repository.Attempt, error) {
	value, err := json.Marshal(firstSend{Provider: attempt.Provider, Started: attempt.Started.UTC()})
	if err != nil {
		return repository.Attempt{}, fmt.Errorf("encode first send: %w", err)
	}
	_, err = r.kv.Create(ctx, key+FirstSendSuffix, value)
	if err == nil {
		return attempt, nil
	}
	if !errors.Is(err, jetstream.ErrKeyExists) {
		return repository.Attempt{}, fmt.Errorf("%w: record first send: %w", errs.ErrUnavailable, err)
	}
	current, err := r.kv.Get(ctx, key+FirstSendSuffix)
	if err != nil { // even not found: an operator deleted it a moment ago, and the retry records anew
		return repository.Attempt{}, fmt.Errorf("%w: read first send: %w", errs.ErrUnavailable, err)
	}
	var f firstSend
	if err := json.Unmarshal(current.Value(), &f); err != nil {
		return repository.Attempt{}, fmt.Errorf("decode first send: %w", err)
	}
	return repository.Attempt{Provider: f.Provider, Started: f.Started}, nil
}

// Complete succeeds only while the claim is still the key's current revision.
func (r *DeliveryRepository) Complete(ctx context.Context, c repository.Claim, providerRef string) error {
	value, err := json.Marshal(entry{Status: StatusSent, ProviderRef: providerRef})
	if err != nil {
		return fmt.Errorf("encode record: %w", err)
	}
	_, err = r.kv.Update(ctx, c.Key, value, c.Revision)
	switch {
	case errors.Is(err, jetstream.ErrKeyRevisionMismatch):
		return domain.ErrClaimLost // it expired, and maybe another worker claimed it
	case err != nil:
		return fmt.Errorf("%w: record delivery: %w", errs.ErrUnavailable, err)
	}
	return nil
}

// Release deletes the key only at the claim's revision: a claim that already
// ended needs no release. The first send's key stays.
func (r *DeliveryRepository) Release(ctx context.Context, c repository.Claim) error {
	err := r.kv.Delete(ctx, c.Key, jetstream.LastRevision(c.Revision))
	if err != nil && !errors.Is(err, jetstream.ErrKeyRevisionMismatch) {
		return fmt.Errorf("%w: release claim: %w", errs.ErrUnavailable, err)
	}
	return nil
}
