package v1

import (
	"net/http"

	"digital-wallet-prototype-go/internal/wallet"

	"github.com/gin-gonic/gin"
)

func respondIfWalletFrozen(c *gin.Context, w wallet.Wallet) bool {
	if wallet.IsFrozen(w) {
		c.JSON(http.StatusForbidden, gin.H{"error": "wallet is frozen"})
		return true
	}
	return false
}

func validatePositiveAmountCents(c *gin.Context, cents int64, bindErr error) bool {
	if bindErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return false
	}
	if cents < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "amount_cents cannot be negative"})
		return false
	}
	if cents == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "amount_cents must be positive"})
		return false
	}
	return true
}
