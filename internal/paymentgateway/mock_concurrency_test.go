package paymentgateway

import (
	"context"
	"fmt"
	"sync"
	"testing"
)

// Verifies the in-memory PSP mock stays consistent under concurrent load.
func TestMock_ConcurrentChargeDeposit_sameIdempotencyKey(t *testing.T) {
	t.Parallel()
	m := NewMock()
	ctx := context.Background()
	in := DepositInput{WalletID: "w1", AmountCents: 1, IdempotencyKey: "shared-idem"}
	const goroutines = 64
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		go func() {
			defer wg.Done()
			res, err := m.ChargeDeposit(ctx, in)
			if err != nil {
				t.Error(err)
				return
			}
			if res.GatewayPaymentID == "" || !Succeeded(res.Status) {
				t.Errorf("bad result %+v", res)
			}
		}()
	}
	wg.Wait()
	res, err := m.ChargeDeposit(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.charges) != 1 {
		t.Fatalf("expected exactly one charge record, got %d", len(m.charges))
	}
	if _, ok := m.GetCharge(res.GatewayPaymentID); !ok {
		t.Fatal("final id not in store")
	}
}

func TestMock_ConcurrentPayoutWithdrawal_distinctKeys(t *testing.T) {
	t.Parallel()
	m := NewMock()
	ctx := context.Background()
	const goroutines = 48
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		go func(i int) {
			defer wg.Done()
			_, err := m.PayoutWithdrawal(ctx, WithdrawalInput{
				WalletID:       "w1",
				AmountCents:    1,
				IdempotencyKey: fmt.Sprintf("p-%d", i),
			})
			if err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	if len(m.payouts) != goroutines {
		t.Fatalf("want %d payouts got %d", goroutines, len(m.payouts))
	}
}
