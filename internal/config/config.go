package config

import (
	"os"
	"strconv"
	"strings"
)

type Config struct {
	HTTP   HTTPConfig
	DB     DBConfig
	Auth   AuthConfig
	OTP    OTPConfig
	Redis  RedisConfig
	Limits LimitsConfig
	// WalletUnfreezeAllowNonLoopback skips the loopback-only check on POST /api/v1/wallet/unfreeze.
	// Enable in Docker (WALLET_UNFREEZE_ALLOW_NON_LOOPBACK=true): published ports show the peer as the bridge/gateway (e.g. 172.17.0.1), not 127.0.0.1. Dev-only.
	WalletUnfreezeAllowNonLoopback bool
}

// LimitsConfig caps COMPLETED volume (cents) per UTC day / ISO week, separately for deposits and withdrawals.
// Zero values disable that cap. Legacy WALLET_*_VOLUME_LIMIT_CENTS apply to both deposit and withdraw when the split env vars are all unset.
type LimitsConfig struct {
	DailyDepositLimitCents    int64
	WeeklyDepositLimitCents   int64
	DailyWithdrawLimitCents   int64
	WeeklyWithdrawLimitCents  int64
}

type HTTPConfig struct {
	Addr string
}

type DBConfig struct {
	Host     string
	Port     string
	Name     string
	User     string
	Password string
}

type AuthConfig struct {
	JWKSURL     string
	Issuer      string
	Audience    string
	HS256Secret string
}

type OTPConfig struct {
	TTLSeconds int
	// MaxAttempts is the wrong-OTP counter threshold (Redis otp_fail:{user_id} or in-memory).
	// Each consecutive invalid non-empty OTP verify increments the counter, even if no OTP is cached.
	// When the counter reaches MaxAttempts, the wallet is set to FROZEN. Default 5.
	MaxAttempts int
}

type RedisConfig struct {
	Addr     string
	Password string
	DB       int
	Enabled  bool
}

// FromEnv builds configuration from environment variables. For local development, call
// LoadDotEnv() first so variables from a project-root .env file are available.
func FromEnv() Config {
	return Config{
		HTTP: HTTPConfig{
			Addr: envOrDefault("HTTP_ADDR", ":8080"),
		},
		DB: DBConfig{
			Host:     envOrDefault("DB_HOST", "127.0.0.1"),
			Port:     envOrDefault("DB_PORT", "3306"),
			Name:     envOrDefault("DB_NAME", "digital_wallet"),
			User:     envOrDefault("DB_USER", "app"),
			Password: envOrDefault("DB_PASSWORD", "app"),
		},
		Auth: AuthConfig{
			JWKSURL:     os.Getenv("JWT_JWKS_URL"),
			Issuer:      os.Getenv("JWT_ISSUER"),
			Audience:    os.Getenv("JWT_AUDIENCE"),
			HS256Secret: envOrDefault("JWT_HS256_SECRET", "dev-secret"),
		},
		OTP: OTPConfig{
			TTLSeconds:  intEnvOrDefault("OTP_TTL_SECONDS", 300),
			MaxAttempts: intEnvOrDefault("OTP_MAX_ATTEMPTS", 5),
		},
		Redis: RedisConfig{
			Addr:     envOrDefault("REDIS_ADDR", "127.0.0.1:6379"),
			Password: os.Getenv("REDIS_PASSWORD"),
			DB:       intEnvOrDefault("REDIS_DB", 0),
			Enabled:  envOrDefault("REDIS_ENABLED", "false") == "true",
		},
		Limits: limitsFromEnv(),
		WalletUnfreezeAllowNonLoopback: strings.EqualFold(os.Getenv("WALLET_UNFREEZE_ALLOW_NON_LOOPBACK"), "true"),
	}
}

func envOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func intEnvOrDefault(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func int64EnvOrDefault(key string, def int64) int64 {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return def
	}
	return n
}

func limitsFromEnv() LimitsConfig {
	dd := int64EnvOrDefault("WALLET_DAILY_DEPOSIT_LIMIT_CENTS", 0)
	wd := int64EnvOrDefault("WALLET_WEEKLY_DEPOSIT_LIMIT_CENTS", 0)
	dwd := int64EnvOrDefault("WALLET_DAILY_WITHDRAW_LIMIT_CENTS", 0)
	wwd := int64EnvOrDefault("WALLET_WEEKLY_WITHDRAW_LIMIT_CENTS", 0)
	legacyD := int64EnvOrDefault("WALLET_DAILY_VOLUME_LIMIT_CENTS", 0)
	legacyW := int64EnvOrDefault("WALLET_WEEKLY_VOLUME_LIMIT_CENTS", 0)
	if dd == 0 && wd == 0 && dwd == 0 && wwd == 0 && (legacyD > 0 || legacyW > 0) {
		dd, dwd = legacyD, legacyD
		wd, wwd = legacyW, legacyW
	}
	return LimitsConfig{
		DailyDepositLimitCents:   dd,
		WeeklyDepositLimitCents:  wd,
		DailyWithdrawLimitCents:  dwd,
		WeeklyWithdrawLimitCents: wwd,
	}
}

