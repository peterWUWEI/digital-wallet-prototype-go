package v1

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"digital-wallet-prototype-go/internal/paymentgateway"

	"github.com/gin-gonic/gin"
)

func TestRespondPaymentGatewayError_mapping(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		name   string
		err    error
		status int
	}{
		{"timeout sentinel", paymentgateway.ErrTimeout, http.StatusGatewayTimeout},
		{"deadline", context.DeadlineExceeded, http.StatusGatewayTimeout},
		{"declined", paymentgateway.ErrDeclined, http.StatusBadGateway},
		{"generic", context.Canceled, http.StatusBadGateway},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			respondPaymentGatewayError(c, tt.err)
			if w.Code != tt.status {
				t.Fatalf("code %d", w.Code)
			}
		})
	}
}

func TestRespondDepositGateway_declinedStatus(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	if respondDepositGateway(c, paymentgateway.DepositResult{Status: "FAILED", GatewayPaymentID: "x"}, nil) != true {
		t.Fatal("expected abort")
	}
	if w.Code != http.StatusBadGateway {
		t.Fatalf("code %d", w.Code)
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
}
