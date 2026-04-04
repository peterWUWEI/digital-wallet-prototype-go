package volumeredis

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

var (
	// ErrDailyVolumeLimitExceeded is returned when the new amount would exceed the user's daily cap.
	ErrDailyVolumeLimitExceeded = errors.New("daily volume limit exceeded")
	// ErrWeeklyVolumeLimitExceeded is returned when the new amount would exceed the user's weekly cap.
	ErrWeeklyVolumeLimitExceeded = errors.New("weekly volume limit exceeded")
)

// VolumeLimitExceededError wraps a daily or weekly sentinel and carries how many cents may still be
// moved in that period (before the attempted transaction). Use errors.As to read RemainingCents;
// errors.Is still matches ErrDailyVolumeLimitExceeded / ErrWeeklyVolumeLimitExceeded via Unwrap.
type VolumeLimitExceededError struct {
	Sentinel       error
	RemainingCents int64
}

func (e *VolumeLimitExceededError) Error() string {
	if e == nil || e.Sentinel == nil {
		return "volume limit exceeded"
	}
	return e.Sentinel.Error()
}

func (e *VolumeLimitExceededError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Sentinel
}

func clampNonNeg(n int64) int64 {
	if n < 0 {
		return 0
	}
	return n
}

// NewDailyVolumeLimitExceeded returns an error that unwraps to ErrDailyVolumeLimitExceeded with remaining cents in the UTC day.
func NewDailyVolumeLimitExceeded(remainingCents int64) error {
	return &VolumeLimitExceededError{Sentinel: ErrDailyVolumeLimitExceeded, RemainingCents: clampNonNeg(remainingCents)}
}

// NewWeeklyVolumeLimitExceeded returns an error that unwraps to ErrWeeklyVolumeLimitExceeded with remaining cents in the UTC week.
func NewWeeklyVolumeLimitExceeded(remainingCents int64) error {
	return &VolumeLimitExceededError{Sentinel: ErrWeeklyVolumeLimitExceeded, RemainingCents: clampNonNeg(remainingCents)}
}

// UserDayVolumeKey is the Redis key for COMPLETED volume (cents) for userID on the UTC calendar day of now, for deposit or withdraw only.
func UserDayVolumeKey(userID string, kind Kind, now time.Time) string {
	d := startOfUTCDay(now.UTC())
	return fmt.Sprintf("wallet:user:%s:vol:%s:utcday:%s", userID, kind, d.Format("2006-01-02"))
}

// UserWeekVolumeKey is the Redis key for volume since the ISO week Monday (UTC) containing now, for deposit or withdraw only.
func UserWeekVolumeKey(userID string, kind Kind, now time.Time) string {
	w := startOfISOWeekUTC(now.UTC())
	return fmt.Sprintf("wallet:user:%s:vol:%s:utcweek:%s", userID, kind, w.Format("2006-01-02"))
}

func startOfUTCDay(t time.Time) time.Time {
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
}

func startOfISOWeekUTC(t time.Time) time.Time {
	u := t.UTC()
	day := startOfUTCDay(u)
	wd := int(u.Weekday())
	if wd == 0 {
		wd = 7
	}
	return day.AddDate(0, 0, -(wd - 1))
}

func ttlSecondsDayKey(now time.Time) int {
	dayStart := startOfUTCDay(now.UTC())
	next := dayStart.Add(24 * time.Hour)
	s := int(next.Sub(now.UTC()).Seconds()) + 86400 // +1 day after rollover
	if s < 7200 {
		return 172800
	}
	return s
}

func ttlSecondsWeekKey(now time.Time) int {
	wStart := startOfISOWeekUTC(now.UTC())
	wEnd := wStart.Add(7 * 24 * time.Hour)
	s := int(wEnd.Sub(now.UTC()).Seconds()) + 7*86400
	if s < 7200 {
		return 14 * 86400
	}
	return s
}

const tryReserveLua = `
local d = tonumber(redis.call('GET', KEYS[1]) or '0')
local w = tonumber(redis.call('GET', KEYS[2]) or '0')
local amt = tonumber(ARGV[1])
local dailyLim = tonumber(ARGV[2])
local weeklyLim = tonumber(ARGV[3])
if dailyLim > 0 and (d + amt) > dailyLim then return '-1' end
if weeklyLim > 0 and (w + amt) > weeklyLim then return '-2' end
redis.call('INCRBY', KEYS[1], amt)
redis.call('INCRBY', KEYS[2], amt)
local ttlD = tonumber(ARGV[4])
local ttlW = tonumber(ARGV[5])
if ttlD > 0 then redis.call('EXPIRE', KEYS[1], ttlD) end
if ttlW > 0 then redis.call('EXPIRE', KEYS[2], ttlW) end
return 'OK'
`

// Reservation holds Redis keys updated by TryReserve; call Release if the wallet transaction does not complete.
type Reservation struct {
	rdb           *redis.Client
	dayKey        string
	weekKey       string
	amountCents   int64
	reservedAtUTC time.Time
}

// TryReserve atomically checks caps and increments both day and week counters for userID and kind (deposit vs withdraw).
// On failure it returns one of ErrDailyVolumeLimitExceeded / ErrWeeklyVolumeLimitExceeded.
func TryReserve(ctx context.Context, rdb *redis.Client, userID string, kind Kind, amountCents, dailyLimitCents, weeklyLimitCents int64) (*Reservation, error) {
	if rdb == nil {
		return nil, errors.New("redis client is nil")
	}
	if amountCents <= 0 {
		return nil, nil
	}
	now := time.Now().UTC()
	dayKey := UserDayVolumeKey(userID, kind, now)
	weekKey := UserWeekVolumeKey(userID, kind, now)
	ttlD := int64(ttlSecondsDayKey(now))
	ttlW := int64(ttlSecondsWeekKey(now))
	res, err := rdb.Eval(ctx, tryReserveLua, []string{dayKey, weekKey},
		amountCents, dailyLimitCents, weeklyLimitCents, ttlD, ttlW).Result()
	if err != nil {
		return nil, err
	}
	s, _ := res.(string)
	switch s {
	case "OK":
		return &Reservation{rdb: rdb, dayKey: dayKey, weekKey: weekKey, amountCents: amountCents, reservedAtUTC: now}, nil
	case "-1":
		d, gerr := rdb.Get(ctx, dayKey).Int64()
		if gerr == redis.Nil {
			d = 0
		} else if gerr != nil {
			return nil, gerr
		}
		return nil, NewDailyVolumeLimitExceeded(dailyLimitCents - d)
	case "-2":
		wk, gerr := rdb.Get(ctx, weekKey).Int64()
		if gerr == redis.Nil {
			wk = 0
		} else if gerr != nil {
			return nil, gerr
		}
		return nil, NewWeeklyVolumeLimitExceeded(weeklyLimitCents - wk)
	default:
		return nil, fmt.Errorf("volumeredis: unexpected lua result %q", s)
	}
}

// Release rolls back the increment from TryReserve. Safe to call multiple times only if you guarantee idempotency elsewhere;
// typically call at most once per successful TryReserve.
func (r *Reservation) Release(ctx context.Context) error {
	if r == nil || r.rdb == nil || r.amountCents <= 0 {
		return nil
	}
	pipe := r.rdb.TxPipeline()
	pipe.DecrBy(ctx, r.dayKey, r.amountCents)
	pipe.DecrBy(ctx, r.weekKey, r.amountCents)
	_, err := pipe.Exec(ctx)
	return err
}
