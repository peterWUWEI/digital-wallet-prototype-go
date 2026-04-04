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
	t.Setenv("WALLET_UNFREEZE_ALLOW_NON_LOOPBACK", "")
	t.Setenv("WALLET_DAILY_DEPOSIT_LIMIT_CENTS", "")
	t.Setenv("WALLET_WEEKLY_DEPOSIT_LIMIT_CENTS", "")
	t.Setenv("WALLET_DAILY_WITHDRAW_LIMIT_CENTS", "")
	t.Setenv("WALLET_WEEKLY_WITHDRAW_LIMIT_CENTS", "")
	t.Setenv("WALLET_DAILY_VOLUME_LIMIT_CENTS", "")
	t.Setenv("WALLET_WEEKLY_VOLUME_LIMIT_CENTS", "")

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
	if c.WalletUnfreezeAllowNonLoopback {
		t.Fatal("WalletUnfreezeAllowNonLoopback should be false by default")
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
	t.Setenv("WALLET_UNFREEZE_ALLOW_NON_LOOPBACK", "true")
	t.Setenv("WALLET_DAILY_DEPOSIT_LIMIT_CENTS", "")
	t.Setenv("WALLET_WEEKLY_DEPOSIT_LIMIT_CENTS", "")
	t.Setenv("WALLET_DAILY_WITHDRAW_LIMIT_CENTS", "")
	t.Setenv("WALLET_WEEKLY_WITHDRAW_LIMIT_CENTS", "")
	t.Setenv("WALLET_DAILY_VOLUME_LIMIT_CENTS", "")
	t.Setenv("WALLET_WEEKLY_VOLUME_LIMIT_CENTS", "")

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
	if !c.WalletUnfreezeAllowNonLoopback {
		t.Fatal("WalletUnfreezeAllowNonLoopback should be true when env set")
	}
}

func TestIntEnvOrDefault_invalidFallsBack(t *testing.T) {
	t.Setenv("OTP_TTL_SECONDS", "not-a-number")
	c := FromEnv()
	if c.OTP.TTLSeconds != 300 {
		t.Fatalf("OTP.TTLSeconds = %d, want default 300", c.OTP.TTLSeconds)
	}
}

func TestFromEnv_limits_split(t *testing.T) {
	t.Setenv("WALLET_DAILY_DEPOSIT_LIMIT_CENTS", "5000000")
	t.Setenv("WALLET_WEEKLY_DEPOSIT_LIMIT_CENTS", "50000000")
	t.Setenv("WALLET_DAILY_WITHDRAW_LIMIT_CENTS", "1000000")
	t.Setenv("WALLET_WEEKLY_WITHDRAW_LIMIT_CENTS", "10000000")
	t.Setenv("WALLET_DAILY_VOLUME_LIMIT_CENTS", "")
	t.Setenv("WALLET_WEEKLY_VOLUME_LIMIT_CENTS", "")
	c := FromEnv()
	if c.Limits.DailyDepositLimitCents != 5_000_000 || c.Limits.WeeklyDepositLimitCents != 50_000_000 {
		t.Fatalf("deposit Limits = %+v", c.Limits)
	}
	if c.Limits.DailyWithdrawLimitCents != 1_000_000 || c.Limits.WeeklyWithdrawLimitCents != 10_000_000 {
		t.Fatalf("withdraw Limits = %+v", c.Limits)
	}
}

func TestFromEnv_limits_legacyVolumeAppliesToBoth(t *testing.T) {
	t.Setenv("WALLET_DAILY_DEPOSIT_LIMIT_CENTS", "")
	t.Setenv("WALLET_WEEKLY_DEPOSIT_LIMIT_CENTS", "")
	t.Setenv("WALLET_DAILY_WITHDRAW_LIMIT_CENTS", "")
	t.Setenv("WALLET_WEEKLY_WITHDRAW_LIMIT_CENTS", "")
	t.Setenv("WALLET_DAILY_VOLUME_LIMIT_CENTS", "111")
	t.Setenv("WALLET_WEEKLY_VOLUME_LIMIT_CENTS", "222")
	c := FromEnv()
	if c.Limits.DailyDepositLimitCents != 111 || c.Limits.DailyWithdrawLimitCents != 111 {
		t.Fatalf("legacy daily = %+v", c.Limits)
	}
	if c.Limits.WeeklyDepositLimitCents != 222 || c.Limits.WeeklyWithdrawLimitCents != 222 {
		t.Fatalf("legacy weekly = %+v", c.Limits)
	}
}
