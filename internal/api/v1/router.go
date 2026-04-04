package v1

import (
	"database/sql"
	"errors"
	"math"
	"net/http"
	"strings"

	"digital-wallet-prototype-go/internal/config"
	"digital-wallet-prototype-go/internal/otp"
	"digital-wallet-prototype-go/internal/paymentgateway"
	"digital-wallet-prototype-go/internal/store"
	"digital-wallet-prototype-go/internal/transaction"
	"digital-wallet-prototype-go/internal/user"
	"digital-wallet-prototype-go/internal/wallet"

	"github.com/gin-gonic/gin"
	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
)

// transactionWithGateway augments stored ledger rows with PSP correlation IDs (not persisted yet).
type transactionWithGateway struct {
	transaction.Transaction
	GatewayPaymentID string `json:"gateway_payment_id,omitempty"`
	GatewayPayoutID  string `json:"gateway_payout_id,omitempty"`
}

func Register(r gin.IRouter, cfg config.Config, db *sql.DB, gw paymentgateway.Gateway) {
	api := r.Group("/api/v1")

	redisStore := store.NewRedis(cfg.Redis)
	otpSvc := otp.New(cfg.OTP, redisStore.Client())

	uRepo := user.NewRepo(db)
	wRepo := wallet.NewRepo(db)
	tRepo := transaction.NewRepo(db)

	api.GET("/wallet", func(c *gin.Context) {
		userID := c.GetString("user_id")
		w, err := wRepo.GetByUserID(c.Request.Context(), userID)
		if err == wallet.ErrNotFound {
			c.JSON(http.StatusNotFound, gin.H{"error": "wallet not found"})
			return
		}
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
		c.JSON(http.StatusOK, w)
	})

	api.POST("/wallet", func(c *gin.Context) {
		userID := c.GetString("user_id")
		email := c.GetString("email")

		ctx := c.Request.Context()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
		defer tx.Rollback()

		if err := uRepo.Ensure(ctx, tx, userID, email); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}

		if _, err := wRepo.GetByUserIDTx(ctx, tx, userID); err == nil {
			c.JSON(http.StatusConflict, gin.H{"error": "existing wallet found, you cannot own more than one wallet."})
			return
		} else if err != wallet.ErrNotFound {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}

		walletID := uuid.NewString()
		if err := wRepo.Create(ctx, tx, walletID, userID); err != nil {
			var me *mysql.MySQLError
			if errors.As(err, &me) && me.Number == 1062 {
				c.JSON(http.StatusConflict, gin.H{"error": "existing wallet found, you cannot own more than one wallet."})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}

		if err := tx.Commit(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}

		w, err := wRepo.GetByUserID(ctx, userID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
		c.JSON(http.StatusCreated, w)
	})

	type moneyReq struct {
		AmountCents int64 `json:"amount_cents"`
	}

	api.POST("/wallet/deposit", func(c *gin.Context) {
		idemKey := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
		if idemKey == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "missing Idempotency-Key"})
			return
		}

		var req moneyReq
		if err := c.ShouldBindJSON(&req); !validatePositiveAmountCents(c, req.AmountCents, err) {
			return
		}

		ctx := c.Request.Context()
		userID := c.GetString("user_id")
		w, err := wRepo.GetByUserID(ctx, userID)
		if err == wallet.ErrNotFound {
			c.JSON(http.StatusNotFound, gin.H{"error": "wallet not found"})
			return
		}
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}

		// Idempotency via transaction table unique key.
		existing, err := tRepo.GetByIdempotencyKey(ctx, idemKey)
		if err == nil {
			if existing.WalletID != w.WalletID || existing.Type != "DEPOSIT" || existing.AmountCents != req.AmountCents {
				c.JSON(http.StatusConflict, gin.H{"error": "idempotency key reused with different payload"})
				return
			}
			gRes, gErr := gw.ChargeDeposit(ctx, paymentgateway.DepositInput{
				WalletID:       w.WalletID,
				AmountCents:    req.AmountCents,
				IdempotencyKey: idemKey,
			})
			if respondDepositGateway(c, gRes, gErr) {
				return
			}
			c.JSON(http.StatusOK, transactionWithGateway{Transaction: existing, GatewayPaymentID: gRes.GatewayPaymentID})
			return
		}
		if err != transaction.ErrNotFound {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}

		if limErr := enforceVolumeLimits(ctx, tRepo, cfg.Limits, w.WalletID, req.AmountCents); limErr != nil {
			respondVolumeLimitError(c, limErr)
			return
		}

		gRes, gErr := gw.ChargeDeposit(ctx, paymentgateway.DepositInput{
			WalletID:       w.WalletID,
			AmountCents:    req.AmountCents,
			IdempotencyKey: idemKey,
		})
		if respondDepositGateway(c, gRes, gErr) {
			return
		}

		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
		defer tx.Rollback()

		var balance int64
		if err := tx.QueryRowContext(ctx, `SELECT balance_cents FROM wallet WHERE wallet_id = ? FOR UPDATE`, w.WalletID).Scan(&balance); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
		if balance > math.MaxInt64-req.AmountCents {
			c.JSON(http.StatusBadRequest, gin.H{"error": "deposit would exceed the maximum allowed balance"})
			return
		}

		newBal := balance + req.AmountCents
		if _, err := tx.ExecContext(ctx, `UPDATE wallet SET balance_cents = ?, updated_at = CURRENT_TIMESTAMP WHERE wallet_id = ?`, newBal, w.WalletID); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}

		t := transaction.Transaction{
			TransactionID:  uuid.NewString(),
			WalletID:       w.WalletID,
			Type:           "DEPOSIT",
			AmountCents:    req.AmountCents,
			Status:         "COMPLETED",
			IdempotencyKey: idemKey,
		}
		if err := tRepo.Create(ctx, tx, t); err != nil {
			// If duplicate idempotency key raced, surface consistent response.
			if existing2, getErr := tRepo.GetByIdempotencyKey(ctx, idemKey); getErr == nil {
				_ = tx.Commit()
				c.JSON(http.StatusOK, transactionWithGateway{Transaction: existing2, GatewayPaymentID: gRes.GatewayPaymentID})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}

		if err := tx.Commit(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
		created, _ := tRepo.GetByIdempotencyKey(ctx, idemKey)
		c.JSON(http.StatusCreated, transactionWithGateway{Transaction: created, GatewayPaymentID: gRes.GatewayPaymentID})
	})

	api.POST("/wallet/withdraw/otp", func(c *gin.Context) {
		userID := c.GetString("user_id")
		email := c.GetString("email")
		if strings.TrimSpace(email) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "missing email claim in token"})
			return
		}
		// Ensure wallet exists (high-risk op: avoid leaking whether a user exists without wallet)
		if _, err := wRepo.GetByUserID(c.Request.Context(), userID); err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "wallet not found"})
			return
		}
		if err := otpSvc.Request(c.Request.Context(), userID, email); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "otp_sent"})
	})

	type withdrawReq struct {
		AmountCents int64  `json:"amount_cents"`
		OTPCode     string `json:"otp_code"`
	}

	api.POST("/wallet/withdraw", func(c *gin.Context) {
		idemKey := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
		if idemKey == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "missing Idempotency-Key"})
			return
		}

		var req withdrawReq
		if err := c.ShouldBindJSON(&req); !validatePositiveAmountCents(c, req.AmountCents, err) {
			return
		}

		ctx := c.Request.Context()
		userID := c.GetString("user_id")
		w, err := wRepo.GetByUserID(ctx, userID)
		if err == wallet.ErrNotFound {
			c.JSON(http.StatusNotFound, gin.H{"error": "wallet not found"})
			return
		}
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}

		existing, err := tRepo.GetByIdempotencyKey(ctx, idemKey)
		if err == nil {
			if existing.WalletID != w.WalletID || existing.Type != "WITHDRAWAL" || existing.AmountCents != req.AmountCents {
				c.JSON(http.StatusConflict, gin.H{"error": "idempotency key reused with different payload"})
				return
			}
			pRes, pErr := gw.PayoutWithdrawal(ctx, paymentgateway.WithdrawalInput{
				WalletID:       w.WalletID,
				AmountCents:    req.AmountCents,
				IdempotencyKey: idemKey,
			})
			if respondPayoutGateway(c, pRes, pErr) {
				return
			}
			c.JSON(http.StatusOK, transactionWithGateway{Transaction: existing, GatewayPayoutID: pRes.GatewayPayoutID})
			return
		}
		if err != transaction.ErrNotFound {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}

		if limErr := enforceVolumeLimits(ctx, tRepo, cfg.Limits, w.WalletID, req.AmountCents); limErr != nil {
			respondVolumeLimitError(c, limErr)
			return
		}

		ok, err := otpSvc.Verify(ctx, userID, strings.TrimSpace(req.OTPCode))
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
		if !ok {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid otp"})
			return
		}

		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
		defer tx.Rollback()

		var balance int64
		if err := tx.QueryRowContext(ctx, `SELECT balance_cents FROM wallet WHERE wallet_id = ? FOR UPDATE`, w.WalletID).Scan(&balance); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
		if balance < req.AmountCents {
			c.JSON(http.StatusBadRequest, gin.H{"error": "insufficient balance; withdrawal would result in a negative balance"})
			return
		}

		pRes, pErr := gw.PayoutWithdrawal(ctx, paymentgateway.WithdrawalInput{
			WalletID:       w.WalletID,
			AmountCents:    req.AmountCents,
			IdempotencyKey: idemKey,
		})
		if respondPayoutGateway(c, pRes, pErr) {
			return
		}

		newBal := balance - req.AmountCents
		if _, err := tx.ExecContext(ctx, `UPDATE wallet SET balance_cents = ?, updated_at = CURRENT_TIMESTAMP WHERE wallet_id = ?`, newBal, w.WalletID); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}

		t := transaction.Transaction{
			TransactionID:  uuid.NewString(),
			WalletID:       w.WalletID,
			Type:           "WITHDRAWAL",
			AmountCents:    req.AmountCents,
			Status:         "COMPLETED",
			IdempotencyKey: idemKey,
		}
		if err := tRepo.Create(ctx, tx, t); err != nil {
			if existing2, getErr := tRepo.GetByIdempotencyKey(ctx, idemKey); getErr == nil {
				_ = tx.Commit()
				c.JSON(http.StatusOK, transactionWithGateway{Transaction: existing2, GatewayPayoutID: pRes.GatewayPayoutID})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}

		if err := tx.Commit(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
		created, _ := tRepo.GetByIdempotencyKey(ctx, idemKey)
		c.JSON(http.StatusCreated, transactionWithGateway{Transaction: created, GatewayPayoutID: pRes.GatewayPayoutID})
	})

	api.GET("/transactions", func(c *gin.Context) {
		userID := c.GetString("user_id")
		w, err := wRepo.GetByUserID(c.Request.Context(), userID)
		if err == wallet.ErrNotFound {
			c.JSON(http.StatusNotFound, gin.H{"error": "wallet not found"})
			return
		}
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
		out, err := tRepo.ListByWalletID(c.Request.Context(), w.WalletID, 50)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
		c.JSON(http.StatusOK, out)
	})
}

