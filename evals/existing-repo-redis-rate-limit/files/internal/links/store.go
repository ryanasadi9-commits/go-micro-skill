package links

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/redis/go-redis/v9"
)

// Store keeps links.
type Store interface {
	// Create stores l, or fails with ErrCodeTaken if its code exists.
	Create(ctx context.Context, l Link) error
	// Get returns the link with code, or ErrNotFound.
	Get(ctx context.Context, code string) (Link, error)
}

// RedisStore keeps each link as a JSON string under link:<code>.
type RedisStore struct {
	rdb *redis.Client
}

func NewRedisStore(rdb *redis.Client) *RedisStore { return &RedisStore{rdb: rdb} }

func linkKey(code string) string { return "link:" + code }

func (s *RedisStore) Create(ctx context.Context, l Link) error {
	b, err := json.Marshal(l)
	if err != nil {
		return fmt.Errorf("encode link: %w", err)
	}
	ok, err := s.rdb.SetNX(ctx, linkKey(l.Code), b, 0).Result()
	if err != nil {
		return fmt.Errorf("create link: %w", err)
	}
	if !ok {
		return ErrCodeTaken
	}
	return nil
}

func (s *RedisStore) Get(ctx context.Context, code string) (Link, error) {
	b, err := s.rdb.Get(ctx, linkKey(code)).Bytes()
	if errors.Is(err, redis.Nil) {
		return Link{}, ErrNotFound
	}
	if err != nil {
		return Link{}, fmt.Errorf("get link: %w", err)
	}
	var l Link
	if err := json.Unmarshal(b, &l); err != nil {
		return Link{}, fmt.Errorf("decode link: %w", err)
	}
	return l, nil
}
