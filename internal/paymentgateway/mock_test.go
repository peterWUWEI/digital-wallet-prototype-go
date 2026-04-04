package paymentgateway

import (
	"context"
	"testing"
)

func TestMock_ChargeDeposit_idempotent(t *testing.T) {
	m := NewMock()
	ctx := context.Background()
	in := DepositInput{WalletID: "w1", AmountCents: 100, IdempotencyKey: "i1"}
	a, err := m.ChargeDeposit(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.ChargeDeposit(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if a.GatewayPaymentID != b.GatewayPaymentID || a.Status != StatusSucceeded {
		t.Fatalf("a=%+v b=%+v", a, b)
	}
	if _, ok := m.GetCharge(a.GatewayPaymentID); !ok {
		t.Fatal("charge not stored")
	}
}

func TestMock_PayoutWithdrawal_idempotent(t *testing.T) {
	m := NewMock()
	ctx := context.Background()
	in := WithdrawalInput{WalletID: "w1", AmountCents: 50, IdempotencyKey: "p1"}
	a, err := m.PayoutWithdrawal(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.PayoutWithdrawal(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if a.GatewayPayoutID != b.GatewayPayoutID {
		t.Fatal("payout id mismatch")
	}
	if _, ok := m.GetPayout(a.GatewayPayoutID); !ok {
		t.Fatal("payout not stored")
	}
}
