package wallet

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type Wallet struct {
	WalletID      string    `json:"wallet_id"`
	UserID        string    `json:"user_id"`
	BalanceCents  int64     `json:"balance_cents"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

var ErrNotFound = errors.New("not found")

type Repo struct {
	db *sql.DB
}

func NewRepo(db *sql.DB) *Repo {
	return &Repo{db: db}
}

func (r *Repo) GetByUserID(ctx context.Context, userID string) (Wallet, error) {
	var w Wallet
	err := r.db.QueryRowContext(ctx, `
		SELECT wallet_id, user_id, balance_cents, status, created_at, updated_at
		FROM wallet
		WHERE user_id = ?`, userID,
	).Scan(&w.WalletID, &w.UserID, &w.BalanceCents, &w.Status, &w.CreatedAt, &w.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Wallet{}, ErrNotFound
	}
	if err != nil {
		return Wallet{}, err
	}
	return w, nil
}

// GetByUserIDTx returns the wallet for userID using an open transaction (same visibility as subsequent writes in that tx).
func (r *Repo) GetByUserIDTx(ctx context.Context, tx *sql.Tx, userID string) (Wallet, error) {
	var w Wallet
	err := tx.QueryRowContext(ctx, `
		SELECT wallet_id, user_id, balance_cents, status, created_at, updated_at
		FROM wallet
		WHERE user_id = ?`, userID,
	).Scan(&w.WalletID, &w.UserID, &w.BalanceCents, &w.Status, &w.CreatedAt, &w.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Wallet{}, ErrNotFound
	}
	if err != nil {
		return Wallet{}, err
	}
	return w, nil
}

func (r *Repo) Create(ctx context.Context, tx *sql.Tx, walletID, userID string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO wallet (wallet_id, user_id, balance_cents, status, created_at, updated_at)
		VALUES (?, ?, 0, 'ACTIVE', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		walletID, userID,
	)
	return err
}

// SetStatus updates wallet status (e.g. ACTIVE, FROZEN).
func (r *Repo) SetStatus(ctx context.Context, walletID, status string) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE wallet SET status = ?, updated_at = CURRENT_TIMESTAMP WHERE wallet_id = ?`,
		status, walletID,
	)
	return err
}

