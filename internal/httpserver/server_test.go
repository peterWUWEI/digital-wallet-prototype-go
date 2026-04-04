package httpserver

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"digital-wallet-prototype-go/internal/config"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestNew_healthOK(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectPing()

	cfg := config.Config{
		HTTP: config.HTTPConfig{Addr: ":8080"},
		Auth: config.AuthConfig{HS256Secret: "test-secret"},
	}
	srv := New(cfg, db)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	srv.Handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("health code %d body %s", w.Code, w.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestNew_healthDBDown(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectPing().WillReturnError(sql.ErrConnDone)

	cfg := config.Config{
		HTTP: config.HTTPConfig{Addr: ":8080"},
		Auth: config.AuthConfig{HS256Secret: "test-secret"},
	}
	srv := New(cfg, db)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	srv.Handler.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("code %d", w.Code)
	}
}

func TestNew_apidocsRoutes(t *testing.T) {
	db, _, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	cfg := config.Config{
		HTTP: config.HTTPConfig{Addr: ":8080"},
		Auth: config.AuthConfig{HS256Secret: "test-secret"},
	}
	srv := New(cfg, db)

	w := httptest.NewRecorder()
	srv.Handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/docs", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "swagger-ui") {
		t.Fatalf("/docs: code %d body prefix %q", w.Code, truncate(w.Body.String(), 120))
	}

	w2 := httptest.NewRecorder()
	srv.Handler.ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/openapi.yaml", nil))
	if w2.Code != http.StatusOK || !strings.Contains(w2.Body.String(), "openapi: 3.0.3") {
		t.Fatalf("/openapi.yaml: code %d", w2.Code)
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
