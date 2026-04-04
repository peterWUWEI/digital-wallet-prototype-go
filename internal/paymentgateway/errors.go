package paymentgateway

import "errors"

var (
	// ErrDeclined is returned when the PSP rejects the payment without a transport error.
	ErrDeclined = errors.New("payment gateway declined")
	// ErrTimeout is returned when the PSP call times out or the context is cancelled waiting on the PSP.
	ErrTimeout = errors.New("payment gateway timeout")
)
