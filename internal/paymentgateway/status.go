package paymentgateway

import "strings"

const StatusSucceeded = "SUCCEEDED"

// Succeeded reports whether a PSP result status means the operation completed successfully.
func Succeeded(status string) bool {
	return strings.EqualFold(strings.TrimSpace(status), StatusSucceeded)
}
