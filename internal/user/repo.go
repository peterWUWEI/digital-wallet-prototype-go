package user

import (
	"context"
	"database/sql"
)

type Repo struct {
	db *sql.DB
}

func NewRepo(db *sql.DB) *Repo {
	return &Repo{db: db}
}

func (r *Repo) Ensure(ctx context.Context, tx *sql.Tx, userID string, email string) error {
	// We treat JWT subject as the canonical user_id (UUID string).
	// If the row already exists, keep email in sync when provided.
	_, err := tx.ExecContext(ctx, `
		INSERT INTO user (user_id, email, status, created_at, updated_at)
		VALUES (?, ?, 'ACTIVE', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
		ON DUPLICATE KEY UPDATE
			email = IF(VALUES(email) <> '' AND VALUES(email) IS NOT NULL, VALUES(email), email),
			updated_at = CURRENT_TIMESTAMP`,
		userID, email,
	)
	return err
}

