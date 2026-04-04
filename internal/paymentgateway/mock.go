package paymentgateway

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
)


// Mock is an in-memory PSP stand-in: synchronous success, idempotent per IdempotencyKey.
type Mock struct {
	mu sync.RWMutex
	// idempotencyKey -> gateway id (charges and payouts are separate namespaces via prefix)
	chargeByIdem map[string]string
	payoutByIdem map[string]string
	charges      map[string]chargeRecord
	payouts      map[string]payoutRecord
}

type chargeRecord struct {
	GatewayPaymentID string    `json:"gateway_payment_id"`
	WalletID         string    `json:"wallet_id,omitempty"`
	AmountCents      int64     `json:"amount_cents"`
	Status           string    `json:"status"`
	IdempotencyKey   string    `json:"idempotency_key,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

type payoutRecord struct {
	GatewayPayoutID string    `json:"gateway_payout_id"`
	WalletID        string    `json:"wallet_id,omitempty"`
	AmountCents     int64     `json:"amount_cents"`
	Status          string    `json:"status"`
	IdempotencyKey  string    `json:"idempotency_key,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
}

func NewMock() *Mock {
	return &Mock{
		chargeByIdem: make(map[string]string),
		payoutByIdem: make(map[string]string),
		charges:      make(map[string]chargeRecord),
		payouts:      make(map[string]payoutRecord),
	}
}

func (m *Mock) ChargeDeposit(ctx context.Context, in DepositInput) (DepositResult, error) {
	_ = ctx
	m.mu.Lock()
	defer m.mu.Unlock()

	if id, ok := m.chargeByIdem[in.IdempotencyKey]; ok {
		return DepositResult{GatewayPaymentID: id, Status: StatusSucceeded}, nil
	}

	id := "mock_chg_" + uuid.NewString()
	m.chargeByIdem[in.IdempotencyKey] = id
	m.charges[id] = chargeRecord{
		GatewayPaymentID: id,
		WalletID:         in.WalletID,
		AmountCents:      in.AmountCents,
		Status:           StatusSucceeded,
		IdempotencyKey:   in.IdempotencyKey,
		CreatedAt:        time.Now().UTC(),
	}
	return DepositResult{GatewayPaymentID: id, Status: StatusSucceeded}, nil
}

func (m *Mock) PayoutWithdrawal(ctx context.Context, in WithdrawalInput) (WithdrawalResult, error) {
	_ = ctx
	m.mu.Lock()
	defer m.mu.Unlock()

	if id, ok := m.payoutByIdem[in.IdempotencyKey]; ok {
		return WithdrawalResult{GatewayPayoutID: id, Status: StatusSucceeded}, nil
	}

	id := "mock_po_" + uuid.NewString()
	m.payoutByIdem[in.IdempotencyKey] = id
	m.payouts[id] = payoutRecord{
		GatewayPayoutID: id,
		WalletID:        in.WalletID,
		AmountCents:     in.AmountCents,
		Status:          StatusSucceeded,
		IdempotencyKey:  in.IdempotencyKey,
		CreatedAt:       time.Now().UTC(),
	}
	return WithdrawalResult{GatewayPayoutID: id, Status: StatusSucceeded}, nil
}

func (m *Mock) GetCharge(id string) (chargeRecord, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	r, ok := m.charges[id]
	return r, ok
}

func (m *Mock) GetPayout(id string) (payoutRecord, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	r, ok := m.payouts[id]
	return r, ok
}
