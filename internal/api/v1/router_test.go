package v1

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"digital-wallet-prototype-go/internal/config"
	"digital-wallet-prototype-go/internal/paymentgateway"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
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
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE wallet_id = \\? ORDER BY created_at DESC LIMIT \\?").
		WithArgs(testWalletID, 50).
		WillReturnRows(emptyTx)

	r := testRouter(t, db)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/transactions", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("code %d", w.Code)
	}
}
