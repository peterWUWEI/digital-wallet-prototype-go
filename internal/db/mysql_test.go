package db

import (
	"context"
	"database/sql"
	"testing"

	"digital-wallet-prototype-go/internal/config"
)

func TestPing_nilDB(t *testing.T) {
	err := Ping(context.Background(), nil)
	if err != sql.ErrConnDone {
		t.Fatalf("Ping(nil) = %v, want sql.ErrConnDone", err)
	}
}

func TestOpen_returnsDB(t *testing.T) {
	d, err := Open(config.DBConfig{User: "u", Password: "p", Host: "localhost", Port: "3306", Name: "n"})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
}
