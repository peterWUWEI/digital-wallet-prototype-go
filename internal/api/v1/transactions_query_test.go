package v1

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestParseTransactionListQuery_defaults(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/transactions", nil)

	f, page, size, errMsg := parseTransactionListQuery(c)
	if errMsg != "" {
		t.Fatal(errMsg)
	}
	if page != 1 || size != 50 || f.Type != "" {
		t.Fatalf("page=%d size=%d f=%+v", page, size, f)
	}
}

func TestParseTransactionListQuery_pageAndFilters(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	q := "/api/v1/transactions?page=2&page_size=10&type=deposit&created_from=2026-01-01T00:00:00Z&created_to=2026-01-31T00:00:00Z&min_amount_cents=1&max_amount_cents=500"
	c.Request = httptest.NewRequest(http.MethodGet, q, nil)

	f, page, size, errMsg := parseTransactionListQuery(c)
	if errMsg != "" {
		t.Fatal(errMsg)
	}
	if page != 2 || size != 10 || f.Type != "DEPOSIT" {
		t.Fatalf("page=%d size=%d type=%q", page, size, f.Type)
	}
	if f.CreatedFrom == nil || !f.CreatedFrom.Equal(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("from = %v", f.CreatedFrom)
	}
	if f.MinAmountCents == nil || *f.MinAmountCents != 1 || f.MaxAmountCents == nil || *f.MaxAmountCents != 500 {
		t.Fatalf("amount bounds = %v %v", f.MinAmountCents, f.MaxAmountCents)
	}
}

func TestParseTransactionListQuery_errors(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		url string
	}{
		{"/api/v1/transactions?page=0"},
		{"/api/v1/transactions?page=abc"},
		{"/api/v1/transactions?page_size=0"},
		{"/api/v1/transactions?page_size=201"},
		{"/api/v1/transactions?type=FOO"},
		{"/api/v1/transactions?created_from=not-a-date"},
		{"/api/v1/transactions?created_from=2026-02-01T00:00:00Z&created_to=2026-01-01T00:00:00Z"},
		{"/api/v1/transactions?min_amount_cents=x"},
		{"/api/v1/transactions?min_amount_cents=100&max_amount_cents=50"},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodGet, tt.url, nil)
			_, _, _, errMsg := parseTransactionListQuery(c)
			if errMsg == "" {
				t.Fatal("expected error")
			}
		})
	}
}
