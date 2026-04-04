package volumeredis

// Kind selects which per-user Redis volume counters and which env limits apply.
type Kind string

const (
	KindDeposit  Kind = "deposit"
	KindWithdraw Kind = "withdraw"
)
