package store

import (
	"context"

	"digital-wallet-prototype-go/internal/config"

	"github.com/redis/go-redis/v9"
)

type RedisStore struct {
	c *redis.Client
}

func NewRedis(cfg config.RedisConfig) *RedisStore {
	if !cfg.Enabled {
		return nil
	}
	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.Addr,
		Password: cfg.Password,
		DB:       cfg.DB,
	})
	return &RedisStore{c: rdb}
}

func (s *RedisStore) Ping(ctx context.Context) error {
	if s == nil || s.c == nil {
		return redis.ErrClosed
	}
	return s.c.Ping(ctx).Err()
}

func (s *RedisStore) Client() *redis.Client {
	if s == nil {
		return nil
	}
	return s.c
}

