package v1

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"digital-wallet-prototype-go/internal/paymentgateway"

	"github.com/gin-gonic/gin"
	_ "github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
)

// TestConcurrentDeposits_mysqlIntegration exercises the real deposit path (SELECT … FOR UPDATE + commit)
// with many parallel HTTP requests. Requires MySQL with the project schema applied.
//
// Run (example):
//
//	TEST_MYSQL_DSN='app:app@tcp(127.0.0.1:3306)/digital_wallet?parseTime=true&charset=utf8mb4' go test ./internal/api/v1 -run TestConcurrentDeposits_mysqlIntegration -count=1
func TestConcurrentDeposits_mysqlIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set TEST_MYSQL_DSN to run (e.g. app:app@tcp(127.0.0.1:3306)/digital_wallet?parseTime=true&charset=utf8mb4)")
	}

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	pctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := db.PingContext(pctx); err != nil {
		t.Skipf("mysql not reachable: %v", err)
	}

	uid := uuid.NewString()
	wid := uuid.NewString()
	email := fmt.Sprintf("concur-%s@test.local", uid[:8])
	ctx := context.Background()

	_, err = db.ExecContext(ctx, `INSERT INTO user (user_id, email, status) VALUES (?, ?, 'ACTIVE')`, uid, email)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO wallet (wallet_id, user_id, balance_cents, status) VALUES (?, ?, 0, 'ACTIVE')`, wid, uid)
	if err != nil {
		_, _ = db.ExecContext(ctx, `DELETE FROM user WHERE user_id = ?`, uid)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), `DELETE FROM transaction WHERE wallet_id = ?`, wid)
		_, _ = db.ExecContext(context.Background(), `DELETE FROM wallet WHERE wallet_id = ?`, wid)
		_, _ = db.ExecContext(context.Background(), `DELETE FROM user WHERE user_id = ?`, uid)
	})

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	protected := engine.Group("")
	protected.Use(func(c *gin.Context) {
		c.Set("user_id", uid)
		c.Set("email", email)
		c.Next()
	})
	cfg := defaultTestConfig()
	Register(protected, cfg, db, paymentgateway.NewMock())

	const workers = 40
	var wg sync.WaitGroup
	var bad atomic.Int32
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(i int) {
			defer wg.Done()
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/deposit", bytes.NewReader([]byte(`{"amount_cents":1}`)))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", fmt.Sprintf("concur-%s-%d", wid, i))
			engine.ServeHTTP(w, req)
			if w.Code != http.StatusCreated && w.Code != http.StatusOK {
				bad.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if bad.Load() != 0 {
		t.Fatalf("%d of %d deposit requests failed", bad.Load(), workers)
	}

	var bal int64
	if err := db.QueryRowContext(ctx, `SELECT balance_cents FROM wallet WHERE wallet_id = ?`, wid).Scan(&bal); err != nil {
		t.Fatal(err)
	}
	if bal != workers {
		t.Fatalf("wallet balance %d, want %d (lost updates would show lower)", bal, workers)
	}

	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM transaction WHERE wallet_id = ? AND type = 'DEPOSIT' AND status = 'COMPLETED'`, wid).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != workers {
		t.Fatalf("transaction rows %d, want %d", n, workers)
	}
}
