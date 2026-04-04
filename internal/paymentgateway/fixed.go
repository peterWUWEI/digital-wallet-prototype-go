package paymentgateway

import "context"

// Fixed returns fixed outcomes from ChargeDeposit / PayoutWithdrawal (for tests or scripted failures).
type Fixed struct {
	ChargeRes  DepositResult
	ChargeErr  error
	PayoutRes  WithdrawalResult
	PayoutErr  error
}

func (f Fixed) ChargeDeposit(ctx context.Context, in DepositInput) (DepositResult, error) {
	_ = ctx
	_ = in
	return f.ChargeRes, f.ChargeErr
}

func (f Fixed) PayoutWithdrawal(ctx context.Context, in WithdrawalInput) (WithdrawalResult, error) {
	_ = ctx
	_ = in
	return f.PayoutRes, f.PayoutErr
}
