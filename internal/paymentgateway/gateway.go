package paymentgateway

import "context"

// Gateway is the integration surface for an external payment service provider (PSP).
// A production implementation would call HTTP APIs, verify webhooks, and handle async states.
type Gateway interface {
	ChargeDeposit(ctx context.Context, in DepositInput) (DepositResult, error)
	PayoutWithdrawal(ctx context.Context, in WithdrawalInput) (WithdrawalResult, error)
}

type DepositInput struct {
	WalletID        string
	AmountCents     int64
	IdempotencyKey  string
}

type DepositResult struct {
	GatewayPaymentID string
	Status           string
}

type WithdrawalInput struct {
	WalletID        string
	AmountCents     int64
	IdempotencyKey  string
}

type WithdrawalResult struct {
	GatewayPayoutID string
	Status          string
}
