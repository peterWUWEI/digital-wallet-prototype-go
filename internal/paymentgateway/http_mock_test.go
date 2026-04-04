package paymentgateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRegisterMockHTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	m := NewMock()
	r := gin.New()
	RegisterMockHTTP(r.Group("/psp"), m)

	t.Run("charge missing idem", func(t *testing.T) {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/psp/charges", strings.NewReader(`{"wallet_id":"w","amount_cents":100}`))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("code %d", w.Code)
		}
	})

	t.Run("charge invalid body", func(t *testing.T) {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/psp/charges", strings.NewReader(`{"amount_cents":0}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "k")
		r.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("code %d", w.Code)
		}
	})

	t.Run("charge create and get", func(t *testing.T) {
		w := httptest.NewRecorder()
		reqBody := `{"wallet_id":"w","amount_cents":100}`
		req := httptest.NewRequest(http.MethodPost, "/psp/charges", strings.NewReader(reqBody))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "idem-charge-1")
		r.ServeHTTP(w, req)
		if w.Code != http.StatusCreated {
			t.Fatalf("code %d body %s", w.Code, w.Body.String())
		}
		var resp map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		payID, _ := resp["GatewayPaymentID"].(string)
		if payID == "" {
			payID, _ = resp["gateway_payment_id"].(string)
		}
		if payID == "" {
			t.Fatalf("missing payment id: %v", resp)
		}
		st, _ := resp["Status"].(string)
		s2, _ := resp["status"].(string)
		if st != "SUCCEEDED" && s2 != "SUCCEEDED" {
			t.Fatalf("%v", resp)
		}

		w2 := httptest.NewRecorder()
		req2 := httptest.NewRequest(http.MethodGet, "/psp/charges/"+payID, nil)
		r.ServeHTTP(w2, req2)
		if w2.Code != http.StatusOK {
			t.Fatalf("get code %d", w2.Code)
		}

		w3 := httptest.NewRecorder()
		req3 := httptest.NewRequest(http.MethodGet, "/psp/charges/unknown", nil)
		r.ServeHTTP(w3, req3)
		if w3.Code != http.StatusNotFound {
			t.Fatalf("unknown code %d", w3.Code)
		}
	})

	t.Run("payout create and get", func(t *testing.T) {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/psp/payouts", strings.NewReader(`{"wallet_id":"w","amount_cents":25}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "idem-po-1")
		r.ServeHTTP(w, req)
		if w.Code != http.StatusCreated {
			t.Fatalf("code %d", w.Code)
		}
		var pr map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &pr); err != nil {
			t.Fatal(err)
		}
		poID, _ := pr["GatewayPayoutID"].(string)
		if poID == "" {
			poID, _ = pr["gateway_payout_id"].(string)
		}
		if poID == "" {
			t.Fatalf("missing payout id: %v", pr)
		}
		w2 := httptest.NewRecorder()
		req2 := httptest.NewRequest(http.MethodGet, "/psp/payouts/"+poID, nil)
		r.ServeHTTP(w2, req2)
		if w2.Code != http.StatusOK {
			t.Fatalf("get %d", w2.Code)
		}
	})
}
