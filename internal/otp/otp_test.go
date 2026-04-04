package otp

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"digital-wallet-prototype-go/internal/config"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestService_RequestVerify_memory_wrongCodeThenLockout(t *testing.T) {
	s := New(config.OTPConfig{TTLSeconds: 300, MaxAttempts: 3}, nil)
	ctx := context.Background()
	if err := s.Request(ctx, "u1", "e@e.com"); err != nil {
		t.Fatal(err)
	}
	ok, err := s.Verify(ctx, "u1", "")
	if err != nil || ok {
		t.Fatalf("empty code: ok=%v err=%v", ok, err)
	}
	for i := 0; i < 3; i++ {
		ok, err = s.Verify(ctx, "u1", "000000")
		if err != nil {
			t.Fatal(err)
		}
		if ok {
			t.Fatal("wrong code should not verify")
		}
	}
	ok, err = s.Verify(ctx, "u1", "000000")
	if err != nil || ok {
		t.Fatalf("after max attempts: ok=%v err=%v", ok, err)
	}
}

func TestService_RequestVerify_memory_success(t *testing.T) {
	s := New(config.OTPConfig{TTLSeconds: 300, MaxAttempts: 5}, nil)
	ctx := context.Background()
	if err := s.Request(ctx, "u2", "e@e.com"); err != nil {
		t.Fatal(err)
	}
	var code string
	s.mu.Lock()
	code = s.mem["u2"].Code
	s.mu.Unlock()
	ok, err := s.Verify(ctx, "u2", code)
	if err != nil || !ok {
		t.Fatalf("Verify correct: ok=%v err=%v", ok, err)
	}
	ok, err = s.Verify(ctx, "u2", code)
	if err != nil || ok {
		t.Fatalf("second verify should miss key: ok=%v err=%v", ok, err)
	}
}

func TestService_Verify_memory_expired(t *testing.T) {
	s := New(config.OTPConfig{TTLSeconds: -1, MaxAttempts: 5}, nil)
	ctx := context.Background()
	if err := s.Request(ctx, "u3", "e@e.com"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	ok, err := s.Verify(ctx, "u3", "123456")
	if err != nil || ok {
		t.Fatalf("expired: ok=%v err=%v", ok, err)
	}
}

func TestService_RequestVerify_redis(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()

	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	s := New(config.OTPConfig{TTLSeconds: 300, MaxAttempts: 3}, rdb)
	ctx := context.Background()
	if err := s.Request(ctx, "u4", "e@e.com"); err != nil {
		t.Fatal(err)
	}
	raw, err := rdb.Get(ctx, "otp:u4").Result()
	if err != nil {
		t.Fatal(err)
	}
	code := strings.Split(raw, "|")[0]
	ok, err := s.Verify(ctx, "u4", code)
	if err != nil || !ok {
		t.Fatalf("redis verify: ok=%v err=%v", ok, err)
	}
}

func TestService_Verify_redis_wrongIncrementsAttempts(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	s := New(config.OTPConfig{TTLSeconds: 300, MaxAttempts: 5}, rdb)
	ctx := context.Background()
	if err := s.Request(ctx, "u5", "e@e.com"); err != nil {
		t.Fatal(err)
	}
	ok, err := s.Verify(ctx, "u5", "000000")
	if err != nil || ok {
		t.Fatalf("first wrong: ok=%v err=%v", ok, err)
	}
	raw, err := rdb.Get(ctx, "otp:u5").Result()
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(raw, "|")
	if len(parts) != 2 {
		t.Fatalf("raw %q", raw)
	}
	attempts, _ := strconv.Atoi(parts[1])
	if attempts != 1 {
		t.Fatalf("attempts = %d, want 1", attempts)
	}
}

func TestService_Verify_redis_malformedValue(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	_ = rdb.Set(context.Background(), "otp:bad", "no-pipe", 0).Err()

	s := New(config.OTPConfig{TTLSeconds: 300, MaxAttempts: 3}, rdb)
	ok, err := s.Verify(context.Background(), "bad", "123456")
	if err != nil || ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestOtpKey(t *testing.T) {
	if otpKey("abc") != "otp:abc" {
		t.Fatal(otpKey("abc"))
	}
}
