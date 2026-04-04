package v1

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"digital-wallet-prototype-go/internal/config"
	"digital-wallet-prototype-go/internal/transaction"
	"digital-wallet-prototype-go/internal/volumeredis"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

// beginVolumeLimit enforces caps for deposit or withdraw. When Redis is available, counters are per user_id and kind (see volumeredis).
// Otherwise falls back to summing COMPLETED rows of that type from MySQL.
func beginVolumeLimit(ctx context.Context, rdb *redis.Client, userID string, tRepo *transaction.Repo, lim config.LimitsConfig, walletID string, amountCents int64, kind volumeredis.Kind) (*volumeredis.Reservation, error) {
	if amountCents <= 0 {
		return nil, nil
	}
	daily, weekly := limitsForKind(lim, kind)
	if daily == 0 && weekly == 0 {
		return nil, nil
	}
	if rdb != nil {
		return volumeredis.TryReserve(ctx, rdb, userID, kind, amountCents, daily, weekly)
	}
	err := enforceVolumeLimitsDB(ctx, tRepo, lim, walletID, amountCents, kind)
	return nil, err
}

func limitsForKind(lim config.LimitsConfig, kind volumeredis.Kind) (daily, weekly int64) {
	switch kind {
	case volumeredis.KindWithdraw:
		return lim.DailyWithdrawLimitCents, lim.WeeklyWithdrawLimitCents
	default:
		return lim.DailyDepositLimitCents, lim.WeeklyDepositLimitCents
	}
}

func txTypeForKind(kind volumeredis.Kind) string {
	if kind == volumeredis.KindWithdraw {
		return "WITHDRAWAL"
	}
	return "DEPOSIT"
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
	daysSinceMonday := wd - 1
	return day.AddDate(0, 0, -daysSinceMonday)
}

func enforceVolumeLimitsDB(ctx context.Context, tRepo *transaction.Repo, lim config.LimitsConfig, walletID string, extraCents int64, kind volumeredis.Kind) error {
	if extraCents <= 0 {
		return nil
	}
	dailyLim, weeklyLim := limitsForKind(lim, kind)
	txType := txTypeForKind(kind)
	now := time.Now().UTC()
	if dailyLim > 0 {
		v, err := tRepo.SumCompletedVolumeSinceByType(ctx, walletID, txType, startOfUTCDay(now))
		if err != nil {
			return err
		}
		if v+extraCents > dailyLim {
			return volumeredis.NewDailyVolumeLimitExceeded(dailyLim - v)
		}
	}
	if weeklyLim > 0 {
		v, err := tRepo.SumCompletedVolumeSinceByType(ctx, walletID, txType, startOfISOWeekUTC(now))
		if err != nil {
			return err
		}
		if v+extraCents > weeklyLim {
			return volumeredis.NewWeeklyVolumeLimitExceeded(weeklyLim - v)
		}
	}
	return nil
}

func respondVolumeLimitError(c *gin.Context, err error, kind volumeredis.Kind) {
	scope := "deposit"
	if kind == volumeredis.KindWithdraw {
		scope = "withdrawal"
	}
	var vle *volumeredis.VolumeLimitExceededError
	if errors.As(err, &vle) {
		rem := strconv.FormatInt(vle.RemainingCents, 10)
		switch {
		case errors.Is(err, volumeredis.ErrDailyVolumeLimitExceeded):
			c.JSON(http.StatusBadRequest, gin.H{
				"error":                    "daily " + scope + " limit reached; remaining volume for today (UTC) is " + rem + " cents; please try a smaller amount or try again tomorrow",
				"remaining_volume_cents":   vle.RemainingCents,
				"limit_period":             "daily",
			})
			return
		case errors.Is(err, volumeredis.ErrWeeklyVolumeLimitExceeded):
			c.JSON(http.StatusBadRequest, gin.H{
				"error":                    "weekly " + scope + " limit reached; remaining volume for this week (UTC) is " + rem + " cents; please try a smaller amount or try again next week",
				"remaining_volume_cents":   vle.RemainingCents,
				"limit_period":             "weekly",
			})
			return
		}
	}
	switch {
	case errors.Is(err, volumeredis.ErrDailyVolumeLimitExceeded):
		c.JSON(http.StatusBadRequest, gin.H{"error": "daily " + scope + " limit reached; please try again tomorrow"})
	case errors.Is(err, volumeredis.ErrWeeklyVolumeLimitExceeded):
		c.JSON(http.StatusBadRequest, gin.H{"error": "weekly " + scope + " limit reached; please try again next week"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
	}
}
