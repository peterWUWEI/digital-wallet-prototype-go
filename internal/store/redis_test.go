package store

import (
	"context"
	"testing"

	"digital-wallet-prototype-go/internal/config"

	"github.com/alicebob/miniredis/v2"
)

func TestNewRedis_disabled(t *testing.T) {
	s := NewRedis(config.RedisConfig{Enabled: false})
	if s != nil {
		t.Fatal("expected nil when Redis disabled")
	}
}

func TestRedisStore_Client_nilStore(t *testing.T) {
	var s *RedisStore
	if s.Client() != nil {
		t.Fatal("nil store Client should be nil")
	}
}

func TestRedisStore_Ping_nilReceiver(t *testing.T) {
	var s *RedisStore
	err := s.Ping(context.Background())
	if err == nil {
		t.Fatal("expected error pinging nil store")
	}
}

func TestNewRedis_enabledPing(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()

	s := NewRedis(config.RedisConfig{Enabled: true, Addr: mr.Addr()})
	if s == nil {
		t.Fatal("expected store")
	}
	if err := s.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.Client() == nil {
		t.Fatal("expected redis client")
	}
}
