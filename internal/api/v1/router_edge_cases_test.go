package v1

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"digital-wallet-prototype-go/internal/paymentgateway"
	"digital-wallet-prototype-go/internal/volumeredis"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestAPI_POST_deposit_negativeAmount(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	r := testRouter(t, db)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/deposit", bytes.NewReader([]byte(`{"amount_cents":-100}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "neg-1")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if body["error"] != "amount_cents cannot be negative" {
		t.Fatalf("body %v", body)
	}
}

func TestAPI_POST_withdraw_negativeAmount(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	r := testRouter(t, db)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/withdraw", bytes.NewReader([]byte(`{"amount_cents":-1,"otp_code":"x"}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "w-neg")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("code %d", w.Code)
	}
}

func TestAPI_POST_deposit_overflowBalance(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	walletRows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(math.MaxInt64-50), "ACTIVE", now, now)

	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(walletRows)
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE idempotency_key = \\?").
		WithArgs("ovf-1").
		WillReturnError(sql.ErrNoRows)
	mock.ExpectBegin()
	mock.ExpectQuery("(?s)SELECT balance_cents FROM wallet WHERE wallet_id = \\? FOR UPDATE").
		WithArgs(testWalletID).
		WillReturnRows(sqlmock.NewRows([]string{"balance_cents"}).AddRow(int64(math.MaxInt64-50)))
	mock.ExpectRollback()

	cfg := defaultTestConfig()
	r := testRouterFull(t, db, paymentgateway.NewMock(), cfg)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/deposit", bytes.NewReader([]byte(`{"amount_cents":100}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "ovf-1")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAPI_POST_deposit_dailyLimitExceeded(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	walletRows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(0), "ACTIVE", now, now)

	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(walletRows)
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE idempotency_key = \\?").
		WithArgs("lim-d1").
		WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("(?s)SELECT COALESCE\\(SUM\\(amount_cents\\), 0\\)").
		WithArgs(testWalletID, "DEPOSIT", sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"s"}).AddRow(int64(900)))

	cfg := defaultTestConfig()
	cfg.Limits.DailyDepositLimitCents = 1000
	r := testRouterFull(t, db, paymentgateway.NewMock(), cfg)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/deposit", bytes.NewReader([]byte(`{"amount_cents":200}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "lim-d1")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	wantErr := "daily deposit limit reached; remaining volume for today (UTC) is 100 cents; please try a smaller amount or try again tomorrow"
	if body["error"] != wantErr || body["limit_period"] != "daily" || int64(body["remaining_volume_cents"].(float64)) != 100 {
		t.Fatalf("got %v", body)
	}
}

// With Redis enabled, daily/weekly caps use per-user_id counters in Redis (not MySQL SUM).
func TestAPI_POST_deposit_dailyLimitExceeded_redis(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()

	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()
	ctx := context.Background()
	dayKey := volumeredis.UserDayVolumeKey(testUserID, volumeredis.KindDeposit, time.Now().UTC())
	if err := rdb.Set(ctx, dayKey, 900, 0).Err(); err != nil {
		t.Fatal(err)
	}

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	walletRows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(0), "ACTIVE", now, now)

	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(walletRows)
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE idempotency_key = \\?").
		WithArgs("lim-redis-d1").
		WillReturnError(sql.ErrNoRows)

	cfg := defaultTestConfig()
	cfg.Redis.Enabled = true
	cfg.Redis.Addr = mr.Addr()
	cfg.Limits.DailyDepositLimitCents = 1000
	r := testRouterFull(t, db, paymentgateway.NewMock(), cfg)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/deposit", bytes.NewReader([]byte(`{"amount_cents":200}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "lim-redis-d1")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	wantErr := "daily deposit limit reached; remaining volume for today (UTC) is 100 cents; please try a smaller amount or try again tomorrow"
	if body["error"] != wantErr || body["limit_period"] != "daily" || int64(body["remaining_volume_cents"].(float64)) != 100 {
		t.Fatalf("got %v", body)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAPI_POST_deposit_weeklyLimitExceeded(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	walletRows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(0), "ACTIVE", now, now)

	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(walletRows)
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE idempotency_key = \\?").
		WithArgs("lim-w1").
		WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("(?s)SELECT COALESCE\\(SUM\\(amount_cents\\), 0\\)").
		WithArgs(testWalletID, "DEPOSIT", sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"s"}).AddRow(int64(9900)))

	cfg := defaultTestConfig()
	cfg.Limits.WeeklyDepositLimitCents = 10000
	r := testRouterFull(t, db, paymentgateway.NewMock(), cfg)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/deposit", bytes.NewReader([]byte(`{"amount_cents":200}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "lim-w1")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	wantErr := "weekly deposit limit reached; remaining volume for this week (UTC) is 100 cents; please try a smaller amount or try again next week"
	if body["error"] != wantErr || body["limit_period"] != "weekly" || int64(body["remaining_volume_cents"].(float64)) != 100 {
		t.Fatalf("got %v", body)
	}
}

// Sample limits matching .env.example defaults: daily $10,000 (1_000_000 cents).
func TestAPI_POST_deposit_dailyLimitReached_sampleEnvDefault(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	walletRows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(0), "ACTIVE", now, now)

	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(walletRows)
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE idempotency_key = \\?").
		WithArgs("lim-daily-1m").
		WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("(?s)SELECT COALESCE\\(SUM\\(amount_cents\\), 0\\)").
		WithArgs(testWalletID, "DEPOSIT", sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"s"}).AddRow(int64(1_000_000)))

	cfg := defaultTestConfig()
	cfg.Limits.DailyDepositLimitCents = 1_000_000
	cfg.Limits.WeeklyDepositLimitCents = 0
	r := testRouterFull(t, db, paymentgateway.NewMock(), cfg)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/deposit", bytes.NewReader([]byte(`{"amount_cents":1}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "lim-daily-1m")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	wantErr := "daily deposit limit reached; remaining volume for today (UTC) is 0 cents; please try a smaller amount or try again tomorrow"
	if body["error"] != wantErr || body["limit_period"] != "daily" || int64(body["remaining_volume_cents"].(float64)) != 0 {
		t.Fatalf("got %v", body)
	}
}

// Sample limits matching .env.example defaults: weekly $100,000 (10_000_000 cents).
func TestAPI_POST_deposit_weeklyLimitReached_sampleEnvDefault(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	walletRows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(0), "ACTIVE", now, now)

	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(walletRows)
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE idempotency_key = \\?").
		WithArgs("lim-weekly-10m").
		WillReturnError(sql.ErrNoRows)
	// Daily cap disabled; weekly COMPLETED volume already at the weekly limit (.env.example default).
	mock.ExpectQuery("(?s)SELECT COALESCE\\(SUM\\(amount_cents\\), 0\\)").
		WithArgs(testWalletID, "DEPOSIT", sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"s"}).AddRow(int64(10_000_000)))

	cfg := defaultTestConfig()
	cfg.Limits.DailyDepositLimitCents = 0
	cfg.Limits.WeeklyDepositLimitCents = 10_000_000
	r := testRouterFull(t, db, paymentgateway.NewMock(), cfg)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/deposit", bytes.NewReader([]byte(`{"amount_cents":1}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "lim-weekly-10m")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	wantErr := "weekly deposit limit reached; remaining volume for this week (UTC) is 0 cents; please try a smaller amount or try again next week"
	if body["error"] != wantErr || body["limit_period"] != "weekly" || int64(body["remaining_volume_cents"].(float64)) != 0 {
		t.Fatalf("got %v", body)
	}
}

// Mirror .env: WALLET_DAILY_DEPOSIT_LIMIT_CENTS / WALLET_WEEKLY_DEPOSIT_LIMIT_CENTS / WALLET_DAILY_WITHDRAW_LIMIT_CENTS / WALLET_WEEKLY_WITHDRAW_LIMIT_CENTS
const (
	envDailyDepositCents   int64 = 5_000_000
	envWeeklyDepositCents  int64 = 50_000_000
	envDailyWithdrawCents  int64 = 1_000_000
	envWeeklyWithdrawCents int64 = 10_000_000
)

func TestAPI_POST_deposit_dailyLimitExceeded_envFigures_redis(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()

	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()
	dayKey := volumeredis.UserDayVolumeKey(testUserID, volumeredis.KindDeposit, time.Now().UTC())
	if err := rdb.Set(context.Background(), dayKey, envDailyDepositCents, 0).Err(); err != nil {
		t.Fatal(err)
	}

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	walletRows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(0), "ACTIVE", now, now)
	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(walletRows)
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE idempotency_key = \\?").
		WithArgs("env-dep-daily").
		WillReturnError(sql.ErrNoRows)

	cfg := defaultTestConfig()
	cfg.Redis.Enabled = true
	cfg.Redis.Addr = mr.Addr()
	cfg.Limits.DailyDepositLimitCents = envDailyDepositCents
	cfg.Limits.WeeklyDepositLimitCents = 0
	r := testRouterFull(t, db, paymentgateway.NewMock(), cfg)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/deposit", bytes.NewReader([]byte(`{"amount_cents":1}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "env-dep-daily")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	wantErr := "daily deposit limit reached; remaining volume for today (UTC) is 0 cents; please try a smaller amount or try again tomorrow"
	if body["error"] != wantErr || body["limit_period"] != "daily" || int64(body["remaining_volume_cents"].(float64)) != 0 {
		t.Fatalf("got %v", body)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAPI_POST_deposit_weeklyLimitExceeded_envFigures_redis(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()

	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()
	wk := volumeredis.UserWeekVolumeKey(testUserID, volumeredis.KindDeposit, time.Now().UTC())
	if err := rdb.Set(context.Background(), wk, envWeeklyDepositCents, 0).Err(); err != nil {
		t.Fatal(err)
	}

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	walletRows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(0), "ACTIVE", now, now)
	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(walletRows)
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE idempotency_key = \\?").
		WithArgs("env-dep-weekly").
		WillReturnError(sql.ErrNoRows)

	cfg := defaultTestConfig()
	cfg.Redis.Enabled = true
	cfg.Redis.Addr = mr.Addr()
	cfg.Limits.DailyDepositLimitCents = 0
	cfg.Limits.WeeklyDepositLimitCents = envWeeklyDepositCents
	r := testRouterFull(t, db, paymentgateway.NewMock(), cfg)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/deposit", bytes.NewReader([]byte(`{"amount_cents":1}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "env-dep-weekly")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	wantErr := "weekly deposit limit reached; remaining volume for this week (UTC) is 0 cents; please try a smaller amount or try again next week"
	if body["error"] != wantErr || body["limit_period"] != "weekly" || int64(body["remaining_volume_cents"].(float64)) != 0 {
		t.Fatalf("got %v", body)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAPI_POST_withdraw_dailyLimitExceeded_envFigures_redis(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()

	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()
	ctx := context.Background()
	dayKey := volumeredis.UserDayVolumeKey(testUserID, volumeredis.KindWithdraw, time.Now().UTC())
	if err := rdb.Set(ctx, dayKey, envDailyWithdrawCents, 0).Err(); err != nil {
		t.Fatal(err)
	}
	if err := rdb.Set(ctx, "otp:"+testUserID, "424242", 0).Err(); err != nil {
		t.Fatal(err)
	}

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	walletRows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(5_000_000), "ACTIVE", now, now)
	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(walletRows)
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE idempotency_key = \\?").
		WithArgs("env-wd-daily").
		WillReturnError(sql.ErrNoRows)

	cfg := defaultTestConfig()
	cfg.Redis.Enabled = true
	cfg.Redis.Addr = mr.Addr()
	cfg.Limits.DailyWithdrawLimitCents = envDailyWithdrawCents
	cfg.Limits.WeeklyWithdrawLimitCents = 0
	r := testRouterFull(t, db, paymentgateway.NewMock(), cfg)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/withdraw", bytes.NewReader([]byte(`{"amount_cents":1,"otp_code":"424242"}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "env-wd-daily")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	wantErr := "daily withdrawal limit reached; remaining volume for today (UTC) is 0 cents; please try a smaller amount or try again tomorrow"
	if body["error"] != wantErr || body["limit_period"] != "daily" || int64(body["remaining_volume_cents"].(float64)) != 0 {
		t.Fatalf("got %v", body)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAPI_POST_withdraw_weeklyLimitExceeded_envFigures_redis(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()

	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()
	ctx := context.Background()
	wk := volumeredis.UserWeekVolumeKey(testUserID, volumeredis.KindWithdraw, time.Now().UTC())
	if err := rdb.Set(ctx, wk, envWeeklyWithdrawCents, 0).Err(); err != nil {
		t.Fatal(err)
	}
	if err := rdb.Set(ctx, "otp:"+testUserID, "131313", 0).Err(); err != nil {
		t.Fatal(err)
	}

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	walletRows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(5_000_000), "ACTIVE", now, now)
	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(walletRows)
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE idempotency_key = \\?").
		WithArgs("env-wd-weekly").
		WillReturnError(sql.ErrNoRows)

	cfg := defaultTestConfig()
	cfg.Redis.Enabled = true
	cfg.Redis.Addr = mr.Addr()
	cfg.Limits.DailyWithdrawLimitCents = 0
	cfg.Limits.WeeklyWithdrawLimitCents = envWeeklyWithdrawCents
	r := testRouterFull(t, db, paymentgateway.NewMock(), cfg)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/withdraw", bytes.NewReader([]byte(`{"amount_cents":1,"otp_code":"131313"}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "env-wd-weekly")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	wantErr := "weekly withdrawal limit reached; remaining volume for this week (UTC) is 0 cents; please try a smaller amount or try again next week"
	if body["error"] != wantErr || body["limit_period"] != "weekly" || int64(body["remaining_volume_cents"].(float64)) != 0 {
		t.Fatalf("got %v", body)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAPI_POST_deposit_gatewayTimeout(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	walletRows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(0), "ACTIVE", now, now)
	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(walletRows)
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE idempotency_key = \\?").
		WithArgs("to-1").
		WillReturnError(sql.ErrNoRows)

	gw := paymentgateway.Fixed{ChargeErr: paymentgateway.ErrTimeout}
	r := testRouterFull(t, db, gw, defaultTestConfig())
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/deposit", bytes.NewReader([]byte(`{"amount_cents":10}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "to-1")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusGatewayTimeout {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAPI_POST_deposit_gatewayDeclined(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	walletRows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(0), "ACTIVE", now, now)
	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(walletRows)
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE idempotency_key = \\?").
		WithArgs("dec-1").
		WillReturnError(sql.ErrNoRows)

	gw := paymentgateway.Fixed{ChargeErr: paymentgateway.ErrDeclined}
	r := testRouterFull(t, db, gw, defaultTestConfig())
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/deposit", bytes.NewReader([]byte(`{"amount_cents":10}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "dec-1")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadGateway {
		t.Fatalf("code %d", w.Code)
	}
}

func TestAPI_POST_deposit_gatewayFailedStatus(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	walletRows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(0), "ACTIVE", now, now)
	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(walletRows)
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE idempotency_key = \\?").
		WithArgs("st-1").
		WillReturnError(sql.ErrNoRows)

	gw := paymentgateway.Fixed{ChargeRes: paymentgateway.DepositResult{GatewayPaymentID: "g1", Status: "FAILED"}}
	r := testRouterFull(t, db, gw, defaultTestConfig())
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/deposit", bytes.NewReader([]byte(`{"amount_cents":10}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "st-1")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadGateway {
		t.Fatalf("code %d", w.Code)
	}
}

func TestAPI_POST_withdraw_insufficientBalance(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	walletRows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(10), "ACTIVE", now, now)

	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(walletRows)
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE idempotency_key = \\?").
		WithArgs("insuf-1").
		WillReturnError(sql.ErrNoRows)
	mock.ExpectBegin()
	mock.ExpectQuery("(?s)SELECT balance_cents FROM wallet WHERE wallet_id = \\? FOR UPDATE").
		WithArgs(testWalletID).
		WillReturnRows(sqlmock.NewRows([]string{"balance_cents"}).AddRow(int64(10)))
	mock.ExpectRollback()

	cfg := defaultTestConfig()
	cfg.Redis.Enabled = true
	cfg.Redis.Addr = mr.Addr()
	r := testRouterFull(t, db, paymentgateway.NewMock(), cfg)

	seed := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = seed.Close() })
	if err := seed.Set(context.Background(), "otp:"+testUserID, "123456|0", 10*time.Minute).Err(); err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	body := `{"amount_cents":50,"otp_code":"123456"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/withdraw", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "insuf-1")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["error"] != "insufficient balance; withdrawal would result in a negative balance" {
		t.Fatalf("got %v", resp)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAPI_POST_withdraw_gatewayTimeout(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	walletRows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(100), "ACTIVE", now, now)

	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(walletRows)
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE idempotency_key = \\?").
		WithArgs("w-to-1").
		WillReturnError(sql.ErrNoRows)
	mock.ExpectBegin()
	mock.ExpectQuery("(?s)SELECT balance_cents FROM wallet WHERE wallet_id = \\? FOR UPDATE").
		WithArgs(testWalletID).
		WillReturnRows(sqlmock.NewRows([]string{"balance_cents"}).AddRow(int64(100)))
	mock.ExpectRollback()

	cfg := defaultTestConfig()
	cfg.Redis.Enabled = true
	cfg.Redis.Addr = mr.Addr()
	gw := paymentgateway.Fixed{PayoutErr: paymentgateway.ErrTimeout}
	r := testRouterFull(t, db, gw, cfg)

	seed := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = seed.Close() })
	_ = seed.Set(context.Background(), "otp:"+testUserID, "999999|0", 10*time.Minute).Err()

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/withdraw", bytes.NewReader([]byte(`{"amount_cents":10,"otp_code":"999999"}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "w-to-1")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusGatewayTimeout {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
}
