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

func TestRepo_ListByWalletIDPage_defaults(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	empty := sqlmock.NewRows([]string{"transaction_id", "wallet_id", "type", "amount_cents", "status", "idempotency_key", "created_at"})
	mock.ExpectQuery("(?s)SELECT COUNT\\(\\*\\) FROM transaction WHERE wallet_id = \\?").
		WithArgs("w1").
		WillReturnRows(sqlmock.NewRows([]string{"c"}).AddRow(int64(0)))
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE wallet_id = \\? ORDER BY created_at DESC LIMIT \\? OFFSET \\?").
		WithArgs("w1", 10, 0).
		WillReturnRows(empty)

	r := NewRepo(db)
	res, err := r.ListByWalletIDPage(context.Background(), "w1", ListFilters{}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 0 || len(res.Items) != 0 || res.Page != 1 || res.PageSize != 10 {
		t.Fatalf("res = %+v", res)
	}
}

func TestRepo_ListByWalletIDPage_rowsAndTotal(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ts := time.Now().UTC()
	data := sqlmock.NewRows([]string{"transaction_id", "wallet_id", "type", "amount_cents", "status", "idempotency_key", "created_at"}).
		AddRow("t1", "w1", "DEPOSIT", int64(1), "COMPLETED", "a", ts)

	mock.ExpectQuery("(?s)SELECT COUNT\\(\\*\\) FROM transaction WHERE wallet_id = \\?").
		WithArgs("w1").
		WillReturnRows(sqlmock.NewRows([]string{"c"}).AddRow(int64(42)))
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE wallet_id = \\? ORDER BY created_at DESC LIMIT \\? OFFSET \\?").
		WithArgs("w1", 10, 10).
		WillReturnRows(data)

	r := NewRepo(db)
	res, err := r.ListByWalletIDPage(context.Background(), "w1", ListFilters{}, 2, 10)
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 42 || len(res.Items) != 1 || res.Page != 2 || res.PageSize != 10 {
		t.Fatalf("res = %+v", res)
	}
}

func TestRepo_ListByWalletIDPage_withFilters(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 1, 31, 23, 59, 59, 0, time.UTC)
	min := int64(100)
	max := int64(9999)
	f := ListFilters{
		Type:           "DEPOSIT",
		CreatedFrom:    &from,
		CreatedTo:      &to,
		MinAmountCents: &min,
		MaxAmountCents: &max,
	}

	empty := sqlmock.NewRows([]string{"transaction_id", "wallet_id", "type", "amount_cents", "status", "idempotency_key", "created_at"})
	mock.ExpectQuery("(?s)SELECT COUNT\\(\\*\\) FROM transaction WHERE wallet_id = \\? AND type = \\? AND created_at >= \\? AND created_at <= \\? AND amount_cents >= \\? AND amount_cents <= \\?").
		WithArgs("w1", "DEPOSIT", from, to, min, max).
		WillReturnRows(sqlmock.NewRows([]string{"c"}).AddRow(int64(3)))
	mock.ExpectQuery("(?s)SELECT .+ FROM transaction WHERE wallet_id = \\? AND type = \\? AND created_at >= \\? AND created_at <= \\? AND amount_cents >= \\? AND amount_cents <= \\? ORDER BY created_at DESC LIMIT \\? OFFSET \\?").
		WithArgs("w1", "DEPOSIT", from, to, min, max, 50, 0).
		WillReturnRows(empty)

	r := NewRepo(db)
	res, err := r.ListByWalletIDPage(context.Background(), "w1", f, 1, 50)
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 3 || res.Page != 1 {
		t.Fatalf("res = %+v", res)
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

func TestRepo_SumCompletedVolumeSinceByType(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	since := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	mock.ExpectQuery("(?s)SELECT COALESCE\\(SUM\\(amount_cents\\), 0\\)").
		WithArgs("w1", "DEPOSIT", since).
		WillReturnRows(sqlmock.NewRows([]string{"sum"}).AddRow(int64(400)))

	r := NewRepo(db)
	n, err := r.SumCompletedVolumeSinceByType(context.Background(), "w1", "DEPOSIT", since)
	if err != nil {
		t.Fatal(err)
	}
	if n != 400 {
		t.Fatalf("sum = %d", n)
	}
}
