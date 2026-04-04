package otp

import (
	"context"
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
	out, err := s.Verify(ctx, "u1", "")
	if err != nil || out.OK || out.TooManyWrongAttempts {
		t.Fatalf("empty code: %+v err=%v", out, err)
	}
	for i := 0; i < 2; i++ {
		out, err = s.Verify(ctx, "u1", "000000")
		if err != nil {
			t.Fatal(err)
		}
		if out.OK || out.TooManyWrongAttempts {
			t.Fatalf("wrong %d: %+v", i, out)
		}
	}
	out, err = s.Verify(ctx, "u1", "000000")
	if err != nil || out.OK || !out.TooManyWrongAttempts {
		t.Fatalf("third wrong should lock: %+v err=%v", out, err)
	}
	out, err = s.Verify(ctx, "u1", "000000")
	if err != nil || out.OK || out.TooManyWrongAttempts {
		t.Fatalf("after lockout: %+v err=%v", out, err)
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
	out, err := s.Verify(ctx, "u2", code)
	if err != nil || !out.OK || out.TooManyWrongAttempts {
		t.Fatalf("Verify correct: %+v err=%v", out, err)
	}
	out, err = s.Verify(ctx, "u2", code)
	if err != nil || out.OK || out.TooManyWrongAttempts {
		t.Fatalf("second verify should miss key: %+v err=%v", out, err)
	}
}

func TestService_Verify_memory_expired(t *testing.T) {
	s := New(config.OTPConfig{TTLSeconds: -1, MaxAttempts: 5}, nil)
	ctx := context.Background()
	if err := s.Request(ctx, "u3", "e@e.com"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	out, err := s.Verify(ctx, "u3", "123456")
	if err != nil || out.OK {
		t.Fatalf("expired: %+v err=%v", out, err)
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
	if strings.Contains(raw, "|") {
		t.Fatalf("otp value should be code only, got %q", raw)
	}
	out, err := s.Verify(ctx, "u4", raw)
	if err != nil || !out.OK {
		t.Fatalf("redis verify: %+v err=%v", out, err)
	}
}

func TestService_Verify_redis_noOtpKey_fiveWrongsFreezes(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	s := New(config.OTPConfig{TTLSeconds: 300, MaxAttempts: 5}, rdb)
	ctx := context.Background()
	// No otp:{user} key — wrong codes still count toward freeze.
	for i := 0; i < 4; i++ {
		out, err := s.Verify(ctx, "u-no-otp", "111111")
		if err != nil || out.OK || out.TooManyWrongAttempts {
			t.Fatalf("wrong %d: %+v err=%v", i, out, err)
		}
	}
	out, err := s.Verify(ctx, "u-no-otp", "111111")
	if err != nil || out.OK || !out.TooManyWrongAttempts {
		t.Fatalf("fifth wrong: %+v err=%v", out, err)
	}
}

func TestService_Verify_memory_noRequest_fiveWrongsFreezes(t *testing.T) {
	s := New(config.OTPConfig{TTLSeconds: 300, MaxAttempts: 5}, nil)
	ctx := context.Background()
	for i := 0; i < 4; i++ {
		out, err := s.Verify(ctx, "u-noreq", "000000")
		if err != nil || out.OK || out.TooManyWrongAttempts {
			t.Fatalf("wrong %d: %+v err=%v", i, out, err)
		}
	}
	out, err := s.Verify(ctx, "u-noreq", "000000")
	if err != nil || out.OK || !out.TooManyWrongAttempts {
		t.Fatalf("fifth wrong: %+v err=%v", out, err)
	}
}

func TestService_Verify_redis_wrongIncrementsOtpFailKey(t *testing.T) {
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
	out, err := s.Verify(ctx, "u5", "000000")
	if err != nil || out.OK || out.TooManyWrongAttempts {
		t.Fatalf("first wrong: %+v err=%v", out, err)
	}
	n, err := rdb.Get(ctx, "otp_fail:u5").Int()
	if err != nil || n != 1 {
		t.Fatalf("otp_fail count = %v err=%v", n, err)
	}
	raw, err := rdb.Get(ctx, "otp:u5").Result()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, "|") {
		t.Fatalf("otp should stay code-only %q", raw)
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
	out, err := s.Verify(context.Background(), "bad", "123456")
	if err != nil || out.OK {
		t.Fatalf("%+v err=%v", out, err)
	}
}

func TestService_Verify_redis_fifthWrongTooMany(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	s := New(config.OTPConfig{TTLSeconds: 300, MaxAttempts: 5}, rdb)
	ctx := context.Background()
	_ = rdb.Set(ctx, "otp:u6", "999999", 0).Err()

	for i := 0; i < 4; i++ {
		out, err := s.Verify(ctx, "u6", "000000")
		if err != nil || out.OK || out.TooManyWrongAttempts {
			t.Fatalf("wrong %d: %+v err=%v", i, out, err)
		}
	}
	out, err := s.Verify(ctx, "u6", "000000")
	if err != nil || out.OK || !out.TooManyWrongAttempts {
		t.Fatalf("fifth wrong: %+v err=%v", out, err)
	}
	_, err = rdb.Get(ctx, "otp:u6").Result()
	if err != redis.Nil {
		t.Fatalf("otp key should be deleted: %v", err)
	}
	_, err = rdb.Get(ctx, "otp_fail:u6").Result()
	if err != redis.Nil {
		t.Fatalf("otp_fail should be cleared after lockout: %v", err)
	}
}

func TestService_Verify_redis_successClearsOtpFail(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	s := New(config.OTPConfig{TTLSeconds: 300, MaxAttempts: 5}, rdb)
	ctx := context.Background()
	if err := s.Request(ctx, "u7", "e@e.com"); err != nil {
		t.Fatal(err)
	}
	_, _ = s.Verify(ctx, "u7", "bad")
	if n, err := rdb.Get(ctx, "otp_fail:u7").Int(); err != nil || n != 1 {
		t.Fatalf("expected otp_fail=1 after wrong, got %d err=%v", n, err)
	}
	raw, _ := rdb.Get(ctx, "otp:u7").Result()
	out, err := s.Verify(ctx, "u7", raw)
	if err != nil || !out.OK {
		t.Fatal(err)
	}
	_, err = rdb.Get(ctx, "otp_fail:u7").Result()
	if err != redis.Nil {
		t.Fatalf("otp_fail should be deleted on success: %v", err)
	}
}

func TestService_ResetOTPFailureCount_redis(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	ctx := context.Background()
	if err := rdb.Set(ctx, "otp_fail:ur1", "3", 0).Err(); err != nil {
		t.Fatal(err)
	}
	s := New(config.OTPConfig{TTLSeconds: 300, MaxAttempts: 5}, rdb)
	if err := s.ResetOTPFailureCount(ctx, "ur1"); err != nil {
		t.Fatal(err)
	}
	_, err = rdb.Get(ctx, "otp_fail:ur1").Result()
	if err != redis.Nil {
		t.Fatalf("expected key gone, got err=%v", err)
	}
}

func TestService_ResetOTPFailureCount_memory(t *testing.T) {
	s := New(config.OTPConfig{TTLSeconds: 300, MaxAttempts: 5}, nil)
	ctx := context.Background()
	if err := s.Request(ctx, "um1", "e@e.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Verify(ctx, "um1", "000000"); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	_, hasFail := s.memFail["um1"]
	s.mu.Unlock()
	if !hasFail {
		t.Fatal("expected memFail entry after wrong OTP")
	}
	if err := s.ResetOTPFailureCount(ctx, "um1"); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	_, hasFail = s.memFail["um1"]
	s.mu.Unlock()
	if hasFail {
		t.Fatal("memFail should be cleared")
	}
}

func TestOtpKey(t *testing.T) {
	if otpKey("abc") != "otp:abc" {
		t.Fatal(otpKey("abc"))
	}
	if otpFailKey("abc") != "otp_fail:abc" {
		t.Fatal(otpFailKey("abc"))
	}
}
