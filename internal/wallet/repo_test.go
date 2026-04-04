package wallet

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestRepo_GetByUserID_notFound(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs("missing").
		WillReturnError(sql.ErrNoRows)

	r := NewRepo(db)
	_, err = r.GetByUserID(context.Background(), "missing")
	if err != ErrNotFound {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRepo_GetByUserID_ok(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	rows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow("w1", "u1", int64(100), "ACTIVE", now, now)

	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs("u1").
		WillReturnRows(rows)

	r := NewRepo(db)
	w, err := r.GetByUserID(context.Background(), "u1")
	if err != nil {
		t.Fatal(err)
	}
	if w.WalletID != "w1" || w.UserID != "u1" || w.BalanceCents != 100 {
		t.Fatalf("wallet = %+v", w)
	}
}

func TestRepo_GetByUserIDTx_ok(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	rows := sqlmock.NewRows([]string{"wallet_id", "user_id", "balance_cents", "status", "created_at", "updated_at"}).
		AddRow("w1", "u1", int64(0), "ACTIVE", now, now)

	mock.ExpectBegin()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()

	mock.ExpectQuery("(?s)SELECT .+ FROM wallet WHERE user_id = \\?").
		WithArgs("u1").
		WillReturnRows(rows)

	r := NewRepo(db)
	w, err := r.GetByUserIDTx(context.Background(), tx, "u1")
	if err != nil {
		t.Fatal(err)
	}
	if w.WalletID != "w1" {
		t.Fatalf("got %+v", w)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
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

	mock.ExpectExec("(?s)INSERT INTO wallet").
		WithArgs("w1", "u1").
		WillReturnResult(sqlmock.NewResult(1, 1))

	r := NewRepo(db)
	if err := r.Create(context.Background(), tx, "w1", "u1"); err != nil {
		t.Fatal(err)
	}
}
