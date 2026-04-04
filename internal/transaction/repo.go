package transaction

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type Transaction struct {
	TransactionID   string    `json:"transaction_id"`
	WalletID        string    `json:"wallet_id"`
	Type            string    `json:"type"`
	AmountCents     int64     `json:"amount_cents"`
	Status          string    `json:"status"`
	IdempotencyKey  string    `json:"idempotency_key"`
	CreatedAt       time.Time `json:"created_at"`
}

var ErrNotFound = errors.New("not found")

type Repo struct {
	db *sql.DB
}

func NewRepo(db *sql.DB) *Repo {
	return &Repo{db: db}
}

func (r *Repo) GetByIdempotencyKey(ctx context.Context, key string) (Transaction, error) {
	var t Transaction
	err := r.db.QueryRowContext(ctx, `
		SELECT transaction_id, wallet_id, type, amount_cents, status, idempotency_key, created_at
		FROM transaction
		WHERE idempotency_key = ?`, key,
	).Scan(&t.TransactionID, &t.WalletID, &t.Type, &t.AmountCents, &t.Status, &t.IdempotencyKey, &t.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Transaction{}, ErrNotFound
	}
	if err != nil {
		return Transaction{}, err
	}
	return t, nil
}

func (r *Repo) Create(ctx context.Context, tx *sql.Tx, t Transaction) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO transaction (transaction_id, wallet_id, type, amount_cents, status, idempotency_key, created_at)
		VALUES (?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`,
		t.TransactionID, t.WalletID, t.Type, t.AmountCents, t.Status, t.IdempotencyKey,
	)
	return err
}

func (r *Repo) ListByWalletID(ctx context.Context, walletID string, limit int) ([]Transaction, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT transaction_id, wallet_id, type, amount_cents, status, idempotency_key, created_at
		FROM transaction
		WHERE wallet_id = ?
		ORDER BY created_at DESC
		LIMIT ?`, walletID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Transaction
	for rows.Next() {
		var t Transaction
		if err := rows.Scan(&t.TransactionID, &t.WalletID, &t.Type, &t.AmountCents, &t.Status, &t.IdempotencyKey, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// SumCompletedVolumeSince returns the sum of amount_cents for COMPLETED DEPOSIT and WITHDRAWAL rows since since (inclusive), UTC wall time from DB.
func (r *Repo) SumCompletedVolumeSince(ctx context.Context, walletID string, since time.Time) (int64, error) {
	var sum int64
	err := r.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(amount_cents), 0)
		FROM transaction
		WHERE wallet_id = ?
		  AND status = 'COMPLETED'
		  AND type IN ('DEPOSIT', 'WITHDRAWAL')
		  AND created_at >= ?`,
		walletID, since,
	).Scan(&sum)
	if err != nil {
		return 0, err
	}
	return sum, nil
}

