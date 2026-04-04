package paymentgateway

import (
	"context"
	"testing"
)

func TestFixed_Gateway(t *testing.T) {
	ctx := context.Background()
	f := Fixed{
		ChargeRes: DepositResult{GatewayPaymentID: "c1", Status: StatusSucceeded},
		PayoutRes: WithdrawalResult{GatewayPayoutID: "p1", Status: StatusSucceeded},
	}
	dr, err := f.ChargeDeposit(ctx, DepositInput{})
	if err != nil || dr.GatewayPaymentID != "c1" {
		t.Fatal(dr, err)
	}
	pr, err := f.PayoutWithdrawal(ctx, WithdrawalInput{})
	if err != nil || pr.GatewayPayoutID != "p1" {
		t.Fatal(pr, err)
	}
}
