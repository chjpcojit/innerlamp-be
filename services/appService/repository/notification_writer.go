package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"chjpcoj.com.innerlamp/pkg/database"
	"chjpcoj.com.innerlamp/services/appService/domain"
)

// NotificationWriterStore is the producer-facing adapter: insert a notification
// and delete a target's notifications, both inside the caller's transaction.
type NotificationWriterStore interface {
	domain.NotificationWriter
	domain.NotificationDeleter
}

type notificationWriter struct {
	db database.Database
}

// NewNotificationWriter returns the transaction-aware producer adapter. The
// database handle is kept for symmetry with the other adapters; every write
// goes through the caller's *sql.Tx.
func NewNotificationWriter(db database.Database) NotificationWriterStore {
	return &notificationWriter{db: db}
}

// InsertTx inserts n inside tx. When (user_id, idempotency_key) already exists
// it returns the existing id with created = false and never updates that row;
// the producer's earlier attempt already wrote it. The caller owns commit and
// rollback: this method never begins, commits or rolls back.
func (w *notificationWriter) InsertTx(ctx context.Context, tx *sql.Tx, n domain.NewNotification) (int64, bool, error) {
	if tx == nil {
		return 0, false, errors.New("notification: InsertTx needs the producer's transaction")
	}
	n.IdempotencyKey = strings.TrimSpace(n.IdempotencyKey)
	if err := n.Validate(); err != nil {
		return 0, false, err
	}

	var id int64
	var createdAt time.Time // scanned only to detect the inserted row; the caller does not need it
	err := tx.QueryRowContext(ctx, `INSERT INTO notifications
			(user_id, type, title, body, target_type, target_id, target_date, idempotency_key)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (user_id, idempotency_key) DO NOTHING
		RETURNING id, created_at`,
		n.UserID, string(n.Type), n.Title, n.Body, n.TargetType, n.TargetID, n.TargetDate, n.IdempotencyKey).
		Scan(&id, &createdAt)
	if err == nil {
		return id, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, false, fmt.Errorf("insert notification: %w", err)
	}

	// Conflict: the row already exists for this user and key. Read its id; do
	// not compare or update anything else.
	err = tx.QueryRowContext(ctx, `SELECT id FROM notifications
		WHERE user_id = $1 AND idempotency_key = $2`, n.UserID, n.IdempotencyKey).Scan(&id)
	if err != nil {
		return 0, false, fmt.Errorf("read existing notification: %w", err)
	}
	return id, false, nil
}

// DeleteByTargetTx deletes every notification about the target inside tx and
// returns how many rows were removed. The producer calls it in the same
// transaction that deletes the target, because target_id has no foreign key.
func (w *notificationWriter) DeleteByTargetTx(ctx context.Context, tx *sql.Tx, userID int64, targetType string, targetID int64) (int64, error) {
	if tx == nil {
		return 0, errors.New("notification: DeleteByTargetTx needs the producer's transaction")
	}
	res, err := tx.ExecContext(ctx,
		`DELETE FROM notifications WHERE user_id = $1 AND target_type = $2 AND target_id = $3`,
		userID, targetType, targetID)
	if err != nil {
		return 0, fmt.Errorf("delete notifications for target %s/%d: %w", targetType, targetID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("count deleted notifications: %w", err)
	}
	return n, nil
}
