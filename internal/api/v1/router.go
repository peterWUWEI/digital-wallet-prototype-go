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
	"digital-wallet-prototype-go/internal/volumeredis"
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
	rdb := redisStore.Client()
	otpSvc := otp.New(cfg.OTP, rdb)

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

	// Dev/testing only: loopback TCP peer, or WALLET_UNFREEZE_ALLOW_NON_LOOPBACK (e.g. Docker port publish).
	api.POST("/wallet/unfreeze", func(c *gin.Context) {
		if !WalletUnfreezeRequestRemoteOK(c, cfg.WalletUnfreezeAllowNonLoopback) {
			c.JSON(http.StatusForbidden, gin.H{"error": "unfreeze is only allowed from localhost (loopback), or set WALLET_UNFREEZE_ALLOW_NON_LOOPBACK=true when the peer is not loopback (e.g. Docker)"})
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
		switch w.Status {
		case "FROZEN":
			if err := wRepo.SetStatus(ctx, w.WalletID, "ACTIVE"); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
				return
			}
			w, err = wRepo.GetByUserID(ctx, userID)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
				return
			}
			if err := otpSvc.ResetOTPFailureCount(ctx, userID); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
				return
			}
			c.JSON(http.StatusOK, gin.H{"message": "wallet unfrozen", "wallet": w})
		case "ACTIVE":
			if err := otpSvc.ResetOTPFailureCount(ctx, userID); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
				return
			}
			c.JSON(http.StatusOK, gin.H{"message": "wallet already active", "wallet": w})
		default:
			c.JSON(http.StatusBadRequest, gin.H{"error": "wallet cannot be unfrozen from status " + w.Status})
		}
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
		if respondIfWalletFrozen(c, w) {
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

		var vol *volumeredis.Reservation
		volumeCommitted := false
		defer func() {
			if !volumeCommitted && vol != nil {
				_ = vol.Release(ctx)
			}
		}()

		vol, limErr := beginVolumeLimit(ctx, rdb, userID, tRepo, cfg.Limits, w.WalletID, req.AmountCents, volumeredis.KindDeposit)
		if limErr != nil {
			respondVolumeLimitError(c, limErr, volumeredis.KindDeposit)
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
				if vol != nil {
					_ = vol.Release(ctx)
				}
				volumeCommitted = true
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
		volumeCommitted = true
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
		w, err := wRepo.GetByUserID(c.Request.Context(), userID)
		if err == wallet.ErrNotFound {
			c.JSON(http.StatusNotFound, gin.H{"error": "wallet not found"})
			return
		}
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
		if respondIfWalletFrozen(c, w) {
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
		if respondIfWalletFrozen(c, w) {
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

		out, err := otpSvc.Verify(ctx, userID, strings.TrimSpace(req.OTPCode))
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
		if out.TooManyWrongAttempts {
			if err := wRepo.SetStatus(ctx, w.WalletID, "FROZEN"); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
				return
			}
			c.JSON(http.StatusForbidden, gin.H{"error": "wallet frozen due to repeated failed OTP verification"})
			return
		}
		if !out.OK {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid otp"})
			return
		}

		var vol *volumeredis.Reservation
		volumeCommitted := false
		defer func() {
			if !volumeCommitted && vol != nil {
				_ = vol.Release(ctx)
			}
		}()

		vol, limErr := beginVolumeLimit(ctx, rdb, userID, tRepo, cfg.Limits, w.WalletID, req.AmountCents, volumeredis.KindWithdraw)
		if limErr != nil {
			respondVolumeLimitError(c, limErr, volumeredis.KindWithdraw)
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
				if vol != nil {
					_ = vol.Release(ctx)
				}
				volumeCommitted = true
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
		volumeCommitted = true
		created, _ := tRepo.GetByIdempotencyKey(ctx, idemKey)
		c.JSON(http.StatusCreated, transactionWithGateway{Transaction: created, GatewayPayoutID: pRes.GatewayPayoutID})
	})

	api.GET("/transactions", func(c *gin.Context) {
		filters, page, pageSize, qErr := parseTransactionListQuery(c)
		if qErr != "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": qErr})
			return
		}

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
		out, err := tRepo.ListByWalletIDPage(c.Request.Context(), w.WalletID, filters, page, pageSize)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
		c.JSON(http.StatusOK, out)
	})
}
