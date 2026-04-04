package v1

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"digital-wallet-prototype-go/internal/config"
	"digital-wallet-prototype-go/internal/paymentgateway"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

const (
	testUserID   = "11111111-1111-1111-1111-111111111111"
	testWalletID = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
)

func defaultTestConfig() config.Config {
	return config.Config{
		OTP:    config.OTPConfig{TTLSeconds: 300, MaxAttempts: 5},
		Redis:  config.RedisConfig{Enabled: false},
		Limits: config.LimitsConfig{},
	}
}

func testRouter(t *testing.T, db *sql.DB) *gin.Engine {
	t.Helper()
	return testRouterFull(t, db, paymentgateway.NewMock(), defaultTestConfig())
}

func testRouterFull(t *testing.T, db *sql.DB, gw paymentgateway.Gateway, cfg config.Config) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	protected := r.Group("")
	protected.Use(func(c *gin.Context) {
		c.Set("user_id", testUserID)
		c.Set("email", "test@example.com")
		c.Next()
	})
	if cfg.OTP.TTLSeconds == 0 {
		cfg.OTP.TTLSeconds = 300
	}
	if cfg.OTP.MaxAttempts == 0 {
		cfg.OTP.MaxAttempts = 5
	}
	if gw == nil {
		gw = paymentgateway.NewMock()
	}
	Register(protected, cfg, db, gw)
	return r
}

func TestAPI_GET_wallet_notFound(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnError(sql.ErrNoRows)

	r := testRouter(t, db)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/wallet", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
}

func TestAPI_GET_wallet_ok(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	rows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(42), "ACTIVE", now, now)
	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(rows)

	r := testRouter(t, db)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/wallet", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("code %d", w.Code)
	}
}

func TestAPI_POST_wallet_unfreeze_forbidden_non_loopback(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	r := testRouter(t, db)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/unfreeze", nil)
	// Default httptest RemoteAddr is empty or non-loopback; handler must reject before DB.
	r.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAPI_POST_wallet_unfreeze_frozen_ok_allow_non_loopback(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	frozen := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(100), "FROZEN", now, now)
	active := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(100), "ACTIVE", now, now)

	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(frozen)
	mock.ExpectExec("(?s)UPDATE wallet SET status = \\?, updated_at = CURRENT_TIMESTAMP WHERE wallet_id = \\?").
		WithArgs("ACTIVE", testWalletID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(active)

	cfg := defaultTestConfig()
	cfg.WalletUnfreezeAllowNonLoopback = true
	r := testRouterFull(t, db, paymentgateway.NewMock(), cfg)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/unfreeze", nil)
	// Simulate Docker-style peer (not loopback inside the container).
	req.RemoteAddr = "172.17.0.1:45678"
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAPI_POST_wallet_unfreeze_frozen_ok(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	frozen := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(100), "FROZEN", now, now)
	active := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(100), "ACTIVE", now, now)

	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(frozen)
	mock.ExpectExec("(?s)UPDATE wallet SET status = \\?, updated_at = CURRENT_TIMESTAMP WHERE wallet_id = \\?").
		WithArgs("ACTIVE", testWalletID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(active)

	r := testRouter(t, db)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/unfreeze", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
	var body struct {
		Message string          `json:"message"`
		Wallet  json.RawMessage `json:"wallet"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Message != "wallet unfrozen" {
		t.Fatalf("message %q", body.Message)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAPI_POST_wallet_unfreeze_already_active(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	rows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(0), "ACTIVE", now, now)
	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(rows)

	r := testRouter(t, db)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/unfreeze", nil)
	req.RemoteAddr = "[::1]:9999"
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
	var body struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Message != "wallet already active" {
		t.Fatalf("message %q", body.Message)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAPI_POST_deposit_missingIdempotency(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	r := testRouter(t, db)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/deposit", bytes.NewReader([]byte(`{"amount_cents":100}`)))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("code %d", w.Code)
	}
}

func TestAPI_POST_deposit_success(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	walletRows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(0), "ACTIVE", now, now)
	tid := "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	idem := "idem-deposit-1"
	txRows := sqlmock.NewRows([]string{"transaction_id", "wallet_id", "type", "amount_cents", "status", "idempotency_key", "created_at"}).
		AddRow(tid, testWalletID, "DEPOSIT", int64(100), "COMPLETED", idem, now)

	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(walletRows)
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE idempotency_key = \\?").
		WithArgs(idem).
		WillReturnError(sql.ErrNoRows)
	mock.ExpectBegin()
	mock.ExpectQuery("(?s)SELECT balance_cents FROM wallet WHERE wallet_id = \\? FOR UPDATE").
		WithArgs(testWalletID).
		WillReturnRows(sqlmock.NewRows([]string{"balance_cents"}).AddRow(int64(0)))
	mock.ExpectExec("(?s)UPDATE wallet SET balance_cents").
		WithArgs(int64(100), testWalletID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("(?s)INSERT INTO transaction").
		WithArgs(sqlmock.AnyArg(), testWalletID, "DEPOSIT", int64(100), "COMPLETED", idem).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE idempotency_key = \\?").
		WithArgs(idem).
		WillReturnRows(txRows)

	r := testRouter(t, db)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/deposit", bytes.NewReader([]byte(`{"amount_cents":100}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", idem)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["gateway_payment_id"] == nil || body["gateway_payment_id"] == "" {
		t.Fatalf("missing gateway_payment_id: %v", body)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAPI_POST_withdrawOTP_missingEmail(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	gin.SetMode(gin.TestMode)
	r := gin.New()
	protected := r.Group("")
	protected.Use(func(c *gin.Context) {
		c.Set("user_id", testUserID)
		c.Next()
	})
	cfg := defaultTestConfig()
	Register(protected, cfg, db, paymentgateway.NewMock())

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/wallet/withdraw/otp", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("code %d", w.Code)
	}
}

func TestAPI_POST_withdraw_invalidOTP(t *testing.T) {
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
		WithArgs("w1").
		WillReturnError(sql.ErrNoRows)

	r := testRouter(t, db)
	w := httptest.NewRecorder()
	body := `{"amount_cents":10,"otp_code":"000000"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/withdraw", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "w1")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
}

func TestAPI_POST_withdraw_fifthWrongFreezesWallet(t *testing.T) {
	// Dedicated user so parallel tests do not clobber otp:{userID} in shared miniredis.
	const freezeUser = "22222222-2222-2222-2222-222222222222"
	const freezeWallet = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"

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

	cfg := defaultTestConfig()
	cfg.Redis = config.RedisConfig{Enabled: true, Addr: mr.Addr()}

	now := time.Now().UTC()
	walletActiveRows := func() *sqlmock.Rows {
		return sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
			AddRow(freezeWallet, freezeUser, int64(1000), "ACTIVE", now, now)
	}

	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	if err := rdb.Set(context.Background(), "otp:"+freezeUser, "111111|0", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}

	for i := 1; i <= 4; i++ {
		mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").WithArgs(freezeUser).WillReturnRows(walletActiveRows())
		mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE idempotency_key = \\?").
			WithArgs(fmt.Sprintf("fr-%d", i)).
			WillReturnError(sql.ErrNoRows)
	}

	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").WithArgs(freezeUser).WillReturnRows(walletActiveRows())
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE idempotency_key = \\?").
		WithArgs("fr-5").
		WillReturnError(sql.ErrNoRows)
	mock.ExpectExec("(?s)UPDATE wallet SET status = \\?, updated_at = CURRENT_TIMESTAMP WHERE wallet_id = \\?").
		WithArgs("FROZEN", freezeWallet).
		WillReturnResult(sqlmock.NewResult(0, 1))

	gin.SetMode(gin.TestMode)
	r := gin.New()
	protected := r.Group("")
	protected.Use(func(c *gin.Context) {
		c.Set("user_id", freezeUser)
		c.Set("email", "freeze-test@example.com")
		c.Next()
	})
	if cfg.OTP.TTLSeconds == 0 {
		cfg.OTP.TTLSeconds = 300
	}
	if cfg.OTP.MaxAttempts == 0 {
		cfg.OTP.MaxAttempts = 5
	}
	Register(protected, cfg, db, paymentgateway.NewMock())

	for i := 1; i <= 5; i++ {
		w := httptest.NewRecorder()
		body := `{"amount_cents":10,"otp_code":"wrong"}`
		req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/withdraw", bytes.NewReader([]byte(body)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", fmt.Sprintf("fr-%d", i))
		r.ServeHTTP(w, req)
		want := http.StatusUnauthorized
		if i == 5 {
			want = http.StatusForbidden
		}
		if w.Code != want {
			t.Fatalf("i=%d code %d body %s", i, w.Code, w.Body.String())
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAPI_POST_deposit_rejectedWhenWalletFrozen(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	walletRows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(100), "FROZEN", now, now)
	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(walletRows)

	r := testRouter(t, db)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/deposit", bytes.NewReader([]byte(`{"amount_cents":100}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "frozen-dep")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
}

func TestAPI_POST_deposit_idempotencyConflict(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	walletRows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(0), "ACTIVE", now, now)
	conflictTx := sqlmock.NewRows([]string{"transaction_id", "wallet_id", "type", "amount_cents", "status", "idempotency_key", "created_at"}).
		AddRow("t1", testWalletID, "DEPOSIT", int64(999), "COMPLETED", "idem-x", now)

	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(walletRows)
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE idempotency_key = \\?").
		WithArgs("idem-x").
		WillReturnRows(conflictTx)

	r := testRouter(t, db)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/deposit", bytes.NewReader([]byte(`{"amount_cents":100}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "idem-x")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
}

func TestAPI_POST_wallet_create(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	walletRows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(0), "ACTIVE", now, now)

	mock.ExpectBegin()
	mock.ExpectExec("(?s)INSERT INTO user").
		WithArgs(testUserID, "test@example.com").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnError(sql.ErrNoRows)
	mock.ExpectExec("(?s)INSERT INTO wallet").
		WithArgs(sqlmock.AnyArg(), testUserID).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(walletRows)

	r := testRouter(t, db)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAPI_POST_wallet_create_conflict(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	existingRows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(0), "ACTIVE", now, now)

	mock.ExpectBegin()
	mock.ExpectExec("(?s)INSERT INTO user").
		WithArgs(testUserID, "test@example.com").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(existingRows)

	r := testRouter(t, db)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/wallet", nil))
	if w.Code != http.StatusConflict {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAPI_POST_withdrawOTP_ok(t *testing.T) {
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

	r := testRouter(t, db)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/wallet/withdraw/otp", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
}

func TestAPI_GET_transactions(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	walletRows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(0), "ACTIVE", now, now)
	emptyTx := sqlmock.NewRows([]string{"transaction_id", "wallet_id", "type", "amount_cents", "status", "idempotency_key", "created_at"})
	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(walletRows)
	mock.ExpectQuery("(?s)SELECT COUNT\\(\\*\\) FROM transaction WHERE wallet_id = \\?").
		WithArgs(testWalletID).
		WillReturnRows(sqlmock.NewRows([]string{"c"}).AddRow(int64(0)))
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE wallet_id = \\? ORDER BY created_at DESC LIMIT \\? OFFSET \\?").
		WithArgs(testWalletID, 50, 0).
		WillReturnRows(emptyTx)

	r := testRouter(t, db)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/transactions", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("code %d", w.Code)
	}
}

func TestAPI_GET_transactions_badQuery(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	r := testRouter(t, db)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/transactions?type=INVALID", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
}

func TestAPI_GET_transactions_filtered(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	walletRows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow(testWalletID, testUserID, int64(0), "ACTIVE", now, now)
	emptyTx := sqlmock.NewRows([]string{"transaction_id", "wallet_id", "type", "amount_cents", "status", "idempotency_key", "created_at"})
	from := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC)
	min := int64(10)
	max := int64(999)

	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs(testUserID).
		WillReturnRows(walletRows)
	mock.ExpectQuery("(?s)SELECT COUNT\\(\\*\\) FROM transaction WHERE wallet_id = \\? AND type = \\? AND created_at >= \\? AND created_at <= \\? AND amount_cents >= \\? AND amount_cents <= \\?").
		WithArgs(testWalletID, "WITHDRAWAL", from, to, min, max).
		WillReturnRows(sqlmock.NewRows([]string{"c"}).AddRow(int64(0)))
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE wallet_id = \\? AND type = \\? AND created_at >= \\? AND created_at <= \\? AND amount_cents >= \\? AND amount_cents <= \\? ORDER BY created_at DESC LIMIT \\? OFFSET \\?").
		WithArgs(testWalletID, "WITHDRAWAL", from, to, min, max, 25, 25).
		WillReturnRows(emptyTx)

	r := testRouter(t, db)
	w := httptest.NewRecorder()
	u := "/api/v1/transactions?page=2&page_size=25&type=WITHDRAWAL&created_from=2026-04-01T00:00:00Z&created_to=2026-04-30T00:00:00Z&min_amount_cents=10&max_amount_cents=999"
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, u, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
