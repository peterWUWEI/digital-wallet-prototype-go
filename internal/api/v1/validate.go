package v1

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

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
