package otp

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"digital-wallet-prototype-go/internal/config"

	"github.com/redis/go-redis/v9"
)

type Service struct {
	cfg   config.OTPConfig
	redis *redis.Client

	mu    sync.Mutex
	mem   map[string]record
}

type record struct {
	Code     string
	Expires  time.Time
	Attempts int
}

func New(cfg config.OTPConfig, redisClient *redis.Client) *Service {
	return &Service{
		cfg:   cfg,
		redis: redisClient,
		mem:  make(map[string]record),
	}
}

func (s *Service) Request(ctx context.Context, userID, email string) error {
	code, err := generate6()
	if err != nil {
		return err
	}
	ttl := time.Duration(s.cfg.TTLSeconds) * time.Second

	if s.redis != nil {
		key := otpKey(userID)
		val := fmt.Sprintf("%s|%d", code, 0)
		if err := s.redis.Set(ctx, key, val, ttl).Err(); err != nil {
			return err
		}
	} else {
		s.mu.Lock()
		s.mem[userID] = record{Code: code, Expires: time.Now().Add(ttl), Attempts: 0}
		s.mu.Unlock()
	}

	// Local/dev email sender: log only (never log OTP in production).
	log.Printf("OTP for %s (%s): %s", userID, email, code)
	return nil
}

func (s *Service) Verify(ctx context.Context, userID, code string) (bool, error) {
	if code == "" {
		return false, nil
	}

	if s.redis != nil {
		key := otpKey(userID)
		val, err := s.redis.Get(ctx, key).Result()
		if err == redis.Nil {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		parts := strings.SplitN(val, "|", 2)
		if len(parts) != 2 {
			return false, nil
		}
		stored := parts[0]
		attempts, _ := strconv.Atoi(parts[1])

		if attempts >= s.cfg.MaxAttempts {
			_ = s.redis.Del(ctx, key).Err()
			return false, nil
		}
		if stored != code {
			attempts++
			ttl, _ := s.redis.TTL(ctx, key).Result()
			if ttl <= 0 {
				ttl = time.Duration(s.cfg.TTLSeconds) * time.Second
			}
			_ = s.redis.Set(ctx, key, fmt.Sprintf("%s|%d", stored, attempts), ttl).Err()
			return false, nil
		}
		_ = s.redis.Del(ctx, key).Err()
		return true, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.mem[userID]
	if !ok || time.Now().After(rec.Expires) {
		delete(s.mem, userID)
		return false, nil
	}
	if rec.Attempts >= s.cfg.MaxAttempts {
		delete(s.mem, userID)
		return false, nil
	}
	if rec.Code != code {
		rec.Attempts++
		s.mem[userID] = rec
		return false, nil
	}
	delete(s.mem, userID)
	return true, nil
}

func otpKey(userID string) string {
	return "otp:" + userID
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

