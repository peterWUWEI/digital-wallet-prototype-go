package transaction

import (
	"context"
	"database/sql"
	"errors"
	"strings"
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

// ListFilters restricts rows returned by ListByWalletIDPage. Empty / nil fields impose no restriction.
type ListFilters struct {
	Type           string     // DEPOSIT or WITHDRAWAL
	CreatedFrom    *time.Time // inclusive lower bound on created_at
	CreatedTo      *time.Time // inclusive upper bound on created_at
	MinAmountCents *int64
	MaxAmountCents *int64
}

// PagedList is the JSON shape for GET /transactions.
type PagedList struct {
	Items    []Transaction `json:"items"`
	Page     int           `json:"page"`
	PageSize int           `json:"page_size"`
	Total    int64         `json:"total"`
}

func listWhereArgs(walletID string, f ListFilters) (where string, args []any) {
	parts := []string{"wallet_id = ?"}
	args = []any{walletID}
	if f.Type != "" {
		parts = append(parts, "type = ?")
		args = append(args, f.Type)
	}
	if f.CreatedFrom != nil {
		parts = append(parts, "created_at >= ?")
		args = append(args, *f.CreatedFrom)
	}
	if f.CreatedTo != nil {
		parts = append(parts, "created_at <= ?")
		args = append(args, *f.CreatedTo)
	}
	if f.MinAmountCents != nil {
		parts = append(parts, "amount_cents >= ?")
		args = append(args, *f.MinAmountCents)
	}
	if f.MaxAmountCents != nil {
		parts = append(parts, "amount_cents <= ?")
		args = append(args, *f.MaxAmountCents)
	}
	return strings.Join(parts, " AND "), args
}

// ListByWalletIDPage returns a page of transactions for the wallet, newest first, plus the total matching the filters.
func (r *Repo) ListByWalletIDPage(ctx context.Context, walletID string, filters ListFilters, page, pageSize int) (PagedList, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 10
	}
	offset := (page - 1) * pageSize

	where, args := listWhereArgs(walletID, filters)

	var total int64
	countSQL := "SELECT COUNT(*) FROM transaction WHERE " + where
	if err := r.db.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return PagedList{}, err
	}

	listSQL := `
		SELECT transaction_id, wallet_id, type, amount_cents, status, idempotency_key, created_at
		FROM transaction
		WHERE ` + where + `
		ORDER BY created_at DESC
		LIMIT ? OFFSET ?`
	listArgs := make([]any, len(args), len(args)+2)
	copy(listArgs, args)
	listArgs = append(listArgs, pageSize, offset)

	rows, err := r.db.QueryContext(ctx, listSQL, listArgs...)
	if err != nil {
		return PagedList{}, err
	}
	defer rows.Close()

	var items []Transaction
	for rows.Next() {
		var t Transaction
		if err := rows.Scan(&t.TransactionID, &t.WalletID, &t.Type, &t.AmountCents, &t.Status, &t.IdempotencyKey, &t.CreatedAt); err != nil {
			return PagedList{}, err
		}
		items = append(items, t)
	}
	if err := rows.Err(); err != nil {
		return PagedList{}, err
	}
	if items == nil {
		items = []Transaction{}
	}
	return PagedList{Items: items, Page: page, PageSize: pageSize, Total: total}, nil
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

// SumCompletedVolumeSinceByType returns the sum of amount_cents for COMPLETED rows of a single type (DEPOSIT or WITHDRAWAL) since since (inclusive).
func (r *Repo) SumCompletedVolumeSinceByType(ctx context.Context, walletID, txType string, since time.Time) (int64, error) {
	var sum int64
	err := r.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(amount_cents), 0)
		FROM transaction
		WHERE wallet_id = ?
		  AND status = 'COMPLETED'
		  AND type = ?
		  AND created_at >= ?`,
		walletID, txType, since,
	).Scan(&sum)
	if err != nil {
		return 0, err
	}
	return sum, nil
}

