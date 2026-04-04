package paymentgateway

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// RegisterMockHTTP mounts routes that mimic a minimal external PSP REST API (no auth — dev / local only).
func RegisterMockHTTP(g *gin.RouterGroup, m *Mock) {
	g.POST("/charges", func(c *gin.Context) {
		idem := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
		if idem == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "missing Idempotency-Key"})
			return
		}
		var body struct {
			WalletID    string `json:"wallet_id"`
			AmountCents int64  `json:"amount_cents"`
		}
		if err := c.ShouldBindJSON(&body); err != nil || body.AmountCents <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body: amount_cents required and must be positive"})
			return
		}
		res, err := m.ChargeDeposit(c.Request.Context(), DepositInput{
			WalletID:       body.WalletID,
			AmountCents:    body.AmountCents,
			IdempotencyKey: idem,
		})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "gateway error"})
			return
		}
		c.JSON(http.StatusCreated, res)
	})

	g.GET("/charges/:id", func(c *gin.Context) {
		id := strings.TrimSpace(c.Param("id"))
		rec, ok := m.GetCharge(id)
		if !ok {
			c.JSON(http.StatusNotFound, gin.H{"error": "charge not found"})
			return
		}
		c.JSON(http.StatusOK, rec)
	})

	g.POST("/payouts", func(c *gin.Context) {
		idem := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
		if idem == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "missing Idempotency-Key"})
			return
		}
		var body struct {
			WalletID    string `json:"wallet_id"`
			AmountCents int64  `json:"amount_cents"`
		}
		if err := c.ShouldBindJSON(&body); err != nil || body.AmountCents <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body: amount_cents required and must be positive"})
			return
		}
		res, err := m.PayoutWithdrawal(c.Request.Context(), WithdrawalInput{
			WalletID:       body.WalletID,
			AmountCents:    body.AmountCents,
			IdempotencyKey: idem,
		})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "gateway error"})
			return
		}
		c.JSON(http.StatusCreated, res)
	})

	g.GET("/payouts/:id", func(c *gin.Context) {
		id := strings.TrimSpace(c.Param("id"))
		rec, ok := m.GetPayout(id)
		if !ok {
			c.JSON(http.StatusNotFound, gin.H{"error": "payout not found"})
			return
		}
		c.JSON(http.StatusOK, rec)
	})
}
