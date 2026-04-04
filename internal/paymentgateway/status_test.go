package paymentgateway

import "testing"

func TestSucceeded(t *testing.T) {
	if !Succeeded(StatusSucceeded) || !Succeeded("succeeded") {
		t.Fatal("expected success")
	}
	if Succeeded("FAILED") || Succeeded("") {
		t.Fatal("expected non-success")
	}
}
