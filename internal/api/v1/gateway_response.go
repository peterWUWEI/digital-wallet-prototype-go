package v1

import (
	"context"
	"errors"
	"net/http"

	"digital-wallet-prototype-go/internal/paymentgateway"

	"github.com/gin-gonic/gin"
)

func respondDepositGateway(c *gin.Context, res paymentgateway.DepositResult, err error) bool {
	if err != nil {
		respondPaymentGatewayError(c, err)
		return true
	}
	if !paymentgateway.Succeeded(res.Status) {
		c.JSON(http.StatusBadGateway, gin.H{"error": "payment gateway declined the transaction; please try again or use another method"})
		return true
	}
	return false
}

func respondPayoutGateway(c *gin.Context, res paymentgateway.WithdrawalResult, err error) bool {
	if err != nil {
		respondPaymentGatewayError(c, err)
		return true
	}
	if !paymentgateway.Succeeded(res.Status) {
		c.JSON(http.StatusBadGateway, gin.H{"error": "payment gateway declined the payout; please try again or contact support"})
		return true
	}
	return false
}

func respondPaymentGatewayError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, paymentgateway.ErrTimeout), errors.Is(err, context.DeadlineExceeded):
		c.JSON(http.StatusGatewayTimeout, gin.H{"error": "payment gateway timed out; please try again later"})
	case errors.Is(err, paymentgateway.ErrDeclined):
		c.JSON(http.StatusBadGateway, gin.H{"error": "payment gateway declined the transaction; please try again or use another method"})
	default:
		c.JSON(http.StatusBadGateway, gin.H{"error": "payment gateway error"})
	}
}
