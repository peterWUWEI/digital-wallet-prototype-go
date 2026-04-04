package user

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestRepo_Ensure(t *testing.T) {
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

	mock.ExpectExec("(?s)INSERT INTO user").
		WithArgs("user-1", "a@b.com").
		WillReturnResult(sqlmock.NewResult(1, 1))

	r := NewRepo(db)
	if err := r.Ensure(context.Background(), tx, "user-1", "a@b.com"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
