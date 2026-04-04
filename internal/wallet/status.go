package wallet

// IsFrozen reports whether the wallet is blocked from deposits and withdrawals.
func IsFrozen(w Wallet) bool {
	return w.Status == "FROZEN"
}
