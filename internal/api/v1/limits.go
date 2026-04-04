package v1

import (
	"context"
	"errors"
	"net/http"
	"time"

	"digital-wallet-prototype-go/internal/config"
	"digital-wallet-prototype-go/internal/transaction"

	"github.com/gin-gonic/gin"
)

var (
	errDailyVolumeLimitExceeded  = errors.New("daily volume limit exceeded")
	errWeeklyVolumeLimitExceeded = errors.New("weekly volume limit exceeded")
)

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

func enforceVolumeLimits(ctx context.Context, tRepo *transaction.Repo, lim config.LimitsConfig, walletID string, extraCents int64) error {
	if extraCents <= 0 {
		return nil
	}
	now := time.Now().UTC()
	if lim.DailyVolumeLimitCents > 0 {
		v, err := tRepo.SumCompletedVolumeSince(ctx, walletID, startOfUTCDay(now))
		if err != nil {
			return err
		}
		if v+extraCents > lim.DailyVolumeLimitCents {
			return errDailyVolumeLimitExceeded
		}
	}
	if lim.WeeklyVolumeLimitCents > 0 {
		v, err := tRepo.SumCompletedVolumeSince(ctx, walletID, startOfISOWeekUTC(now))
		if err != nil {
			return err
		}
		if v+extraCents > lim.WeeklyVolumeLimitCents {
			return errWeeklyVolumeLimitExceeded
		}
	}
	return nil
}

func respondVolumeLimitError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, errDailyVolumeLimitExceeded):
		c.JSON(http.StatusBadRequest, gin.H{"error": "daily transaction limit reached; please try again tomorrow"})
	case errors.Is(err, errWeeklyVolumeLimitExceeded):
		c.JSON(http.StatusBadRequest, gin.H{"error": "weekly transaction limit reached; please try again next week"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
	}
}
