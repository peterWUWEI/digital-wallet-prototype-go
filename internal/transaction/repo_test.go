package transaction

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestRepo_GetByIdempotencyKey_notFound(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE idempotency_key = \\?").
		WithArgs("k1").
		WillReturnError(sql.ErrNoRows)

	r := NewRepo(db)
	_, err = r.GetByIdempotencyKey(context.Background(), "k1")
	if err != ErrNotFound {
		t.Fatalf("err = %v", err)
	}
}

func TestRepo_GetByIdempotencyKey_ok(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ts := time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)
	rows := sqlmock.NewRows([]string{"transaction_id", "wallet_id", "type", "amount_cents", "status", "idempotency_key", "created_at"}).
		AddRow("t1", "w1", "DEPOSIT", int64(50), "COMPLETED", "idem", ts)

	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE idempotency_key = \\?").
		WithArgs("idem").
		WillReturnRows(rows)

	r := NewRepo(db)
	tr, err := r.GetByIdempotencyKey(context.Background(), "idem")
	if err != nil {
		t.Fatal(err)
	}
	if tr.TransactionID != "t1" || tr.AmountCents != 50 {
		t.Fatalf("tx = %+v", tr)
	}
}

func TestRepo_Create(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectBegin()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()

	mock.ExpectExec("(?s)INSERT INTO transaction").
		WithArgs("t1", "w1", "DEPOSIT", int64(10), "COMPLETED", "ik").
		WillReturnResult(sqlmock.NewResult(1, 1))

	r := NewRepo(db)
	err = r.Create(context.Background(), tx, Transaction{
		TransactionID:  "t1",
		WalletID:       "w1",
		Type:           "DEPOSIT",
		AmountCents:    10,
		Status:         "COMPLETED",
		IdempotencyKey: "ik",
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRepo_ListByWalletID_limitClamped(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	rows := sqlmock.NewRows([]string{"transaction_id", "wallet_id", "type", "amount_cents", "status", "idempotency_key", "created_at"})
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE wallet_id = \\? ORDER BY created_at DESC LIMIT \\?").
		WithArgs("w1", 50).
		WillReturnRows(rows)

	r := NewRepo(db)
	out, err := r.ListByWalletID(context.Background(), "w1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 0 {
		t.Fatalf("len = %d", len(out))
	}
}

func TestRepo_ListByWalletID_rows(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ts := time.Now().UTC()
	rows := sqlmock.NewRows([]string{"transaction_id", "wallet_id", "type", "amount_cents", "status", "idempotency_key", "created_at"}).
		AddRow("t1", "w1", "DEPOSIT", int64(1), "COMPLETED", "a", ts)

	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE wallet_id = \\? ORDER BY created_at DESC LIMIT \\?").
		WithArgs("w1", 10).
		WillReturnRows(rows)

	r := NewRepo(db)
	out, err := r.ListByWalletID(context.Background(), "w1", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].TransactionID != "t1" {
		t.Fatalf("out = %+v", out)
	}
}

func TestRepo_SumCompletedVolumeSince(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	since := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	mock.ExpectQuery("(?s)SELECT COALESCE\\(SUM\\(amount_cents\\), 0\\)").
		WithArgs("w1", since).
		WillReturnRows(sqlmock.NewRows([]string{"sum"}).AddRow(int64(123)))

	r := NewRepo(db)
	n, err := r.SumCompletedVolumeSince(context.Background(), "w1", since)
	if err != nil {
		t.Fatal(err)
	}
	if n != 123 {
		t.Fatalf("sum = %d", n)
	}
}
