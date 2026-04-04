package config

import (
	"testing"
)

func TestFromEnv_defaults(t *testing.T) {
	t.Setenv("HTTP_ADDR", "")
	t.Setenv("JWT_HS256_SECRET", "")
	t.Setenv("OTP_TTL_SECONDS", "")
	t.Setenv("OTP_MAX_ATTEMPTS", "")
	t.Setenv("REDIS_ENABLED", "")
	t.Setenv("REDIS_DB", "")

	c := FromEnv()
	if c.HTTP.Addr != ":8080" {
		t.Fatalf("HTTP.Addr = %q, want :8080", c.HTTP.Addr)
	}
	if c.Auth.HS256Secret != "dev-secret" {
		t.Fatalf("Auth.HS256Secret = %q", c.Auth.HS256Secret)
	}
	if c.OTP.TTLSeconds != 300 {
		t.Fatalf("OTP.TTLSeconds = %d", c.OTP.TTLSeconds)
	}
	if c.OTP.MaxAttempts != 5 {
		t.Fatalf("OTP.MaxAttempts = %d", c.OTP.MaxAttempts)
	}
	if c.Redis.Enabled {
		t.Fatal("Redis.Enabled should be false")
	}
	if c.Redis.DB != 0 {
		t.Fatalf("Redis.DB = %d", c.Redis.DB)
	}
}

func TestFromEnv_overrides(t *testing.T) {
	t.Setenv("HTTP_ADDR", ":9090")
	t.Setenv("JWT_HS256_SECRET", "x")
	t.Setenv("OTP_TTL_SECONDS", "120")
	t.Setenv("OTP_MAX_ATTEMPTS", "3")
	t.Setenv("REDIS_ENABLED", "true")
	t.Setenv("REDIS_DB", "2")
	t.Setenv("REDIS_ADDR", "redis:6379")

	c := FromEnv()
	if c.HTTP.Addr != ":9090" {
		t.Fatalf("HTTP.Addr = %q", c.HTTP.Addr)
	}
	if c.Auth.HS256Secret != "x" {
		t.Fatalf("Auth.HS256Secret = %q", c.Auth.HS256Secret)
	}
	if c.OTP.TTLSeconds != 120 || c.OTP.MaxAttempts != 3 {
		t.Fatalf("OTP = %+v", c.OTP)
	}
	if !c.Redis.Enabled || c.Redis.Addr != "redis:6379" || c.Redis.DB != 2 {
		t.Fatalf("Redis = %+v", c.Redis)
	}
}

func TestIntEnvOrDefault_invalidFallsBack(t *testing.T) {
	t.Setenv("OTP_TTL_SECONDS", "not-a-number")
	c := FromEnv()
	if c.OTP.TTLSeconds != 300 {
		t.Fatalf("OTP.TTLSeconds = %d, want default 300", c.OTP.TTLSeconds)
	}
}

func TestFromEnv_limits(t *testing.T) {
	t.Setenv("WALLET_DAILY_VOLUME_LIMIT_CENTS", "500000")
	t.Setenv("WALLET_WEEKLY_VOLUME_LIMIT_CENTS", "2000000")
	c := FromEnv()
	if c.Limits.DailyVolumeLimitCents != 500000 || c.Limits.WeeklyVolumeLimitCents != 2000000 {
		t.Fatalf("Limits = %+v", c.Limits)
	}
}
