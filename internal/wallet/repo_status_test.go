package wallet

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestRepo_SetStatus(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectExec("(?s)UPDATE wallet SET status = \\?, updated_at = CURRENT_TIMESTAMP WHERE wallet_id = \\?").
		WithArgs("FROZEN", "w1").
		WillReturnResult(sqlmock.NewResult(0, 1))

	r := NewRepo(db)
	if err := r.SetStatus(context.Background(), "w1", "FROZEN"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
