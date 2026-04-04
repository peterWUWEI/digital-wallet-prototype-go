package volumeredis

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestTryReserve_dailyCap(t *testing.T) {
	mr, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	ctx := context.Background()
	uid := "user-1"
	dayKey := UserDayVolumeKey(uid, KindDeposit, time.Now().UTC())
	require.NoError(t, rdb.Set(ctx, dayKey, 900, 0).Err())

	_, err = TryReserve(ctx, rdb, uid, KindDeposit, 200, 1000, 0)
	require.ErrorIs(t, err, ErrDailyVolumeLimitExceeded)
	var vle *VolumeLimitExceededError
	require.True(t, errors.As(err, &vle))
	require.Equal(t, int64(100), vle.RemainingCents)

	_, err = TryReserve(ctx, rdb, uid, KindDeposit, 100, 1000, 0)
	require.NoError(t, err)
	n, err := rdb.Get(ctx, dayKey).Int()
	require.NoError(t, err)
	require.Equal(t, 1000, n)
}

func TestTryReserve_weeklyCap(t *testing.T) {
	mr, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	ctx := context.Background()
	uid := "user-2"
	wk := UserWeekVolumeKey(uid, KindDeposit, time.Now().UTC())
	require.NoError(t, rdb.Set(ctx, wk, 9900, 0).Err())

	_, err = TryReserve(ctx, rdb, uid, KindDeposit, 200, 0, 10000)
	require.ErrorIs(t, err, ErrWeeklyVolumeLimitExceeded)
	var vle *VolumeLimitExceededError
	require.True(t, errors.As(err, &vle))
	require.Equal(t, int64(100), vle.RemainingCents)
}

func TestTryReserve_depositVsWithdrawKeys(t *testing.T) {
	mr, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	ctx := context.Background()
	uid := "user-4"
	_, err = TryReserve(ctx, rdb, uid, KindDeposit, 10, 1000, 10000)
	require.NoError(t, err)
	_, err = TryReserve(ctx, rdb, uid, KindWithdraw, 20, 1000, 10000)
	require.NoError(t, err)
	dk := UserDayVolumeKey(uid, KindDeposit, time.Now().UTC())
	wk := UserDayVolumeKey(uid, KindWithdraw, time.Now().UTC())
	d, _ := rdb.Get(ctx, dk).Int()
	w, _ := rdb.Get(ctx, wk).Int()
	require.Equal(t, 10, d)
	require.Equal(t, 20, w)
}

func TestReservation_Release(t *testing.T) {
	mr, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	ctx := context.Background()
	uid := "user-3"
	res, err := TryReserve(ctx, rdb, uid, KindDeposit, 50, 1000, 10000)
	require.NoError(t, err)
	require.NoError(t, res.Release(ctx))

	dayKey := UserDayVolumeKey(uid, KindDeposit, time.Now().UTC())
	n, err := rdb.Get(ctx, dayKey).Int()
	require.NoError(t, err)
	require.Equal(t, 0, n)
}
