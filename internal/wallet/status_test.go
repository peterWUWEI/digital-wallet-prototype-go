package wallet

import "testing"

func TestIsFrozen(t *testing.T) {
	if IsFrozen(Wallet{Status: "ACTIVE"}) {
		t.Fatal()
	}
	if !IsFrozen(Wallet{Status: "FROZEN"}) {
		t.Fatal()
	}
}
