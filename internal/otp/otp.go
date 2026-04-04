package otp

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"digital-wallet-prototype-go/internal/config"

	"github.com/redis/go-redis/v9"
)

type Service struct {
	cfg   config.OTPConfig
	redis *redis.Client

	mu      sync.Mutex
	mem     map[string]record
	memFail map[string]failCounter // consecutive wrong OTP count (in-memory fallback)
}

type record struct {
	Code    string
	Expires time.Time
}

type failCounter struct {
	n     int
	until time.Time
}

// VerifyOutcome is the result of verifying a withdraw OTP.
type VerifyOutcome struct {
	OK bool
	// TooManyWrongAttempts is true when consecutive invalid (non-empty) OTP attempts for user_id
	// reached MaxAttempts (default 5), whether or not an OTP was present in Redis/memory.
	// OTP and failure keys are cleared and the wallet should be frozen.
	TooManyWrongAttempts bool
}

func New(cfg config.OTPConfig, redisClient *redis.Client) *Service {
	return &Service{
		cfg:     cfg,
		redis:   redisClient,
		mem:     make(map[string]record),
		memFail: make(map[string]failCounter),
	}
}

func (s *Service) Request(ctx context.Context, userID, email string) error {
	code, err := generate6()
	if err != nil {
		return err
	}
	ttl := time.Duration(s.cfg.TTLSeconds) * time.Second

	if s.redis != nil {
		if err := s.redis.Set(ctx, otpKey(userID), code, ttl).Err(); err != nil {
			return err
		}
	} else {
		s.mu.Lock()
		s.mem[userID] = record{Code: code, Expires: time.Now().Add(ttl)}
		s.mu.Unlock()
	}

	log.Printf("OTP for %s (%s): %s", userID, email, code)
	return nil
}

func (s *Service) Verify(ctx context.Context, userID, code string) (VerifyOutcome, error) {
	if code == "" {
		return VerifyOutcome{}, nil
	}

	if s.redis != nil {
		return s.verifyRedis(ctx, userID, code)
	}
	return s.verifyMemory(userID, code), nil
}

// ResetOTPFailureCount clears the per-user wrong-OTP counter (Redis key otp_fail:{user_id}, or in-memory).
func (s *Service) ResetOTPFailureCount(ctx context.Context, userID string) error {
	if s.redis != nil {
		return s.redis.Del(ctx, otpFailKey(userID)).Err()
	}
	s.mu.Lock()
	delete(s.memFail, userID)
	s.mu.Unlock()
	return nil
}

func (s *Service) verifyRedis(ctx context.Context, userID, code string) (VerifyOutcome, error) {
	key := otpKey(userID)
	val, err := s.redis.Get(ctx, key).Result()
	if err == redis.Nil {
		return s.redisIncrFailureAndMaybeLock(ctx, userID, key)
	}
	if err != nil {
		return VerifyOutcome{}, err
	}
	stored := parseStoredOTPCode(val)
	if stored == "" {
		return s.redisIncrFailureAndMaybeLock(ctx, userID, key)
	}

	if stored == code {
		_ = s.redis.Del(ctx, key, otpFailKey(userID)).Err()
		return VerifyOutcome{OK: true}, nil
	}

	return s.redisIncrFailureAndMaybeLock(ctx, userID, key)
}

func (s *Service) redisIncrFailureAndMaybeLock(ctx context.Context, userID, otpKeyName string) (VerifyOutcome, error) {
	threshold := s.cfg.MaxAttempts
	if threshold < 1 {
		threshold = 5
	}

	fk := otpFailKey(userID)
	n, err := s.redis.Incr(ctx, fk).Result()
	if err != nil {
		return VerifyOutcome{}, err
	}
	ttl := time.Duration(s.cfg.TTLSeconds) * time.Second
	if ttl <= 0 {
		ttl = 300 * time.Second
	}
	_ = s.redis.Expire(ctx, fk, ttl).Err()

	if n >= int64(threshold) {
		_ = s.redis.Del(ctx, otpKeyName, fk).Err()
		return VerifyOutcome{TooManyWrongAttempts: true}, nil
	}
	return VerifyOutcome{}, nil
}

func (s *Service) verifyMemory(userID, code string) VerifyOutcome {
	ttl := time.Duration(s.cfg.TTLSeconds) * time.Second
	if ttl <= 0 {
		ttl = 300 * time.Second
	}
	threshold := s.cfg.MaxAttempts
	if threshold < 1 {
		threshold = 5
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.mem[userID]
	validOTP := ok && !time.Now().After(rec.Expires)

	if !validOTP {
		if ok {
			delete(s.mem, userID)
		}
		return s.memoryIncrFailureLocked(userID, ttl, threshold)
	}

	if rec.Code == code {
		delete(s.mem, userID)
		delete(s.memFail, userID)
		return VerifyOutcome{OK: true}
	}

	return s.memoryIncrFailureLocked(userID, ttl, threshold)
}

// memoryIncrFailureLocked increments the per-user wrong-OTP counter (caller must hold s.mu).
// It clears mem[userID] and memFail[userID] when MaxAttempts is reached.
func (s *Service) memoryIncrFailureLocked(userID string, ttl time.Duration, threshold int) VerifyOutcome {
	now := time.Now()
	fc := s.memFail[userID]
	if now.After(fc.until) {
		fc.n = 0
	}
	fc.n++
	fc.until = now.Add(ttl)
	if fc.n >= threshold {
		delete(s.mem, userID)
		delete(s.memFail, userID)
		return VerifyOutcome{TooManyWrongAttempts: true}
	}
	s.memFail[userID] = fc
	return VerifyOutcome{}
}

// parseStoredOTPCode returns the OTP digits. Supports legacy values "CODE|attempts".
func parseStoredOTPCode(val string) string {
	val = strings.TrimSpace(val)
	if val == "" {
		return ""
	}
	if i := strings.Index(val, "|"); i >= 0 {
		return strings.TrimSpace(val[:i])
	}
	return val
}

func otpKey(userID string) string {
	return "otp:" + userID
}

func otpFailKey(userID string) string {
	return "otp_fail:" + userID
}

func generate6() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	n := binary.LittleEndian.Uint64(b[:])
	code := int(n%900000) + 100000
	return fmt.Sprintf("%06d", code), nil
}
