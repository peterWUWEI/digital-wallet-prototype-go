package v1

import (
	"database/sql"
	"net/http"
	"strings"

	"digital-wallet-prototype-go/internal/config"
	"digital-wallet-prototype-go/internal/otp"
	"digital-wallet-prototype-go/internal/store"
	"digital-wallet-prototype-go/internal/transaction"
	"digital-wallet-prototype-go/internal/user"
	"digital-wallet-prototype-go/internal/wallet"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func Register(r *gin.Engine, cfg config.Config, db *sql.DB) {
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
		idemKey := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
		if idemKey == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "missing Idempotency-Key"})
			return
		}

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

		// Idempotent wallet creation: unique(user_id) ensures a single wallet per user.
		walletID := uuid.NewString()
		if err := wRepo.Create(ctx, tx, walletID, userID); err != nil {
			// If duplicate (wallet already exists), return the existing wallet.
			w, getErr := wRepo.GetByUserID(ctx, userID)
			if getErr == nil {
				_ = tx.Commit()
				c.JSON(http.StatusOK, w)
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
		if err := c.ShouldBindJSON(&req); err != nil || req.AmountCents <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid amount_cents"})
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
			c.JSON(http.StatusOK, existing)
			return
		}
		if err != nil && err != transaction.ErrNotFound {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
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
				c.JSON(http.StatusOK, existing2)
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
		c.JSON(http.StatusCreated, created)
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
		if err := c.ShouldBindJSON(&req); err != nil || req.AmountCents <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid amount_cents"})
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
			c.JSON(http.StatusOK, existing)
			return
		}
		if err != nil && err != transaction.ErrNotFound {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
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
			c.JSON(http.StatusBadRequest, gin.H{"error": "insufficient balance"})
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
				c.JSON(http.StatusOK, existing2)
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
		c.JSON(http.StatusCreated, created)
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

