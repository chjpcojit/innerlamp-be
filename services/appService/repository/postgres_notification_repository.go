package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"chjpcoj.com.innerlamp/pkg/database"
	"chjpcoj.com.innerlamp/services/appService/domain"
)

// notificationColumns is the one read shape of an inbox row.
const notificationColumns = `id, user_id, type, title, body, target_type, target_id, target_date,
	idempotency_key, read_at, created_at`

// NotificationStore is the set of ports the Postgres notification adapter
// serves: the inbox read/state port and the account push switch.
type NotificationStore interface {
	domain.NotificationRepository
	domain.NotificationSettingsRepository
}

type notificationRepository struct {
	db database.Database
}

// NewNotificationRepository returns the Postgres-backed inbox adapter.
func NewNotificationRepository(db database.Database) NotificationStore {
	return &notificationRepository{db: db}
}

// UserTimezone returns users.timezone, the zone page months are cut in.
func (r *notificationRepository) UserTimezone(ctx context.Context, userID int64) (string, error) {
	var tz string
	err := r.db.QueryRow(ctx, `SELECT timezone FROM users WHERE id = $1`, userID).Scan(&tz)
	if errors.Is(err, sql.ErrNoRows) {
		return "", domain.ErrNotificationNotFound
	}
	if err != nil {
		return "", fmt.Errorf("read timezone of user %d: %w", userID, err)
	}
	return tz, nil
}

// ListPage returns up to limit+1 rows of one local month, newest first, with a
// keyset continuation after (created_at, id) when after carries one. It never
// uses OFFSET. hasOlder reports whether any row exists below monthStart, which
// tells the use case whether a next page starts in an older month.
func (r *notificationRepository) ListPage(ctx context.Context, userID int64,
	monthStart, monthEnd time.Time, after *domain.NotificationCursor, limit int) ([]domain.Notification, bool, error) {
	args := []any{userID, monthStart, monthEnd}
	query := `SELECT ` + notificationColumns + ` FROM notifications
		WHERE user_id = $1 AND created_at >= $2 AND created_at < $3`
	if after != nil && after.CreatedAt != nil {
		args = append(args, *after.CreatedAt, after.ID)
		query += fmt.Sprintf(` AND (created_at, id) < ($%d, $%d)`, len(args)-1, len(args))
	}
	args = append(args, limit+1)
	query += fmt.Sprintf(` ORDER BY created_at DESC, id DESC LIMIT $%d`, len(args))

	rows, err := r.db.Query(ctx, query, args...)
	if err != nil {
		return nil, false, fmt.Errorf("query notifications: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []domain.Notification
	for rows.Next() {
		n, err := scanNotification(rows)
		if err != nil {
			return nil, false, fmt.Errorf("scan notification: %w", err)
		}
		out = append(out, *n)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("iterate notifications: %w", err)
	}

	var hasOlder bool
	if err := r.db.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM notifications WHERE user_id = $1 AND created_at < $2)`,
		userID, monthStart).Scan(&hasOlder); err != nil {
		return nil, false, fmt.Errorf("check older notifications: %w", err)
	}
	return out, hasOlder, nil
}

// NewestCreatedAt returns the newest notification's created_at, or nil when the
// user has none.
func (r *notificationRepository) NewestCreatedAt(ctx context.Context, userID int64) (*time.Time, error) {
	var at time.Time
	err := r.db.QueryRow(ctx, `SELECT created_at FROM notifications
		WHERE user_id = $1 ORDER BY created_at DESC, id DESC LIMIT 1`, userID).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find newest notification: %w", err)
	}
	return &at, nil
}

// NextOlderMonth returns the newest created_at strictly before before, or nil
// when the user has no older notification.
func (r *notificationRepository) NextOlderMonth(ctx context.Context, userID int64, before time.Time) (*time.Time, error) {
	var at time.Time
	err := r.db.QueryRow(ctx, `SELECT created_at FROM notifications
		WHERE user_id = $1 AND created_at < $2 ORDER BY created_at DESC LIMIT 1`, userID, before).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find older notification: %w", err)
	}
	return &at, nil
}

// UnreadCount counts the user's unread notifications.
func (r *notificationRepository) UnreadCount(ctx context.Context, userID int64) (int, error) {
	var n int
	if err := r.db.QueryRow(ctx,
		`SELECT count(*) FROM notifications WHERE user_id = $1 AND read_at IS NULL`, userID).Scan(&n); err != nil {
		return 0, fmt.Errorf("count unread notifications: %w", err)
	}
	return n, nil
}

// MarkRead sets read_at only when the row is still unread and returns the
// stored value. An already-read row returns its stored read_at; a missing or
// foreign row is domain.ErrNotificationNotFound, identically.
func (r *notificationRepository) MarkRead(ctx context.Context, userID, id int64, at time.Time) (*time.Time, error) {
	var readAt time.Time
	err := r.db.QueryRow(ctx, `UPDATE notifications SET read_at = $3
		WHERE id = $1 AND user_id = $2 AND read_at IS NULL RETURNING read_at`, id, userID, at).Scan(&readAt)
	if err == nil {
		return &readAt, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("mark notification %d read: %w", id, err)
	}

	var stored sql.NullTime
	err = r.db.QueryRow(ctx, `SELECT read_at FROM notifications WHERE id = $1 AND user_id = $2`,
		id, userID).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotificationNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read notification %d: %w", id, err)
	}
	if !stored.Valid {
		// The row exists and is unread, yet the UPDATE matched nothing: another
		// transaction deleted or read it in between. A uniform 404 is the honest
		// answer, and the client's retry will read the stored state again.
		return nil, domain.ErrNotificationNotFound
	}
	return &stored.Time, nil
}

// MarkAllRead marks every unread notification of the user and returns how many
// rows changed.
func (r *notificationRepository) MarkAllRead(ctx context.Context, userID int64, at time.Time) (int64, error) {
	res, err := r.db.Exec(ctx,
		`UPDATE notifications SET read_at = $2 WHERE user_id = $1 AND read_at IS NULL`, userID, at)
	if err != nil {
		return 0, fmt.Errorf("mark all notifications read for user %d: %w", userID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("count marked notifications: %w", err)
	}
	return n, nil
}

// GetForDispatch loads a committed notification together with the owner's push
// switch in one query.
func (r *notificationRepository) GetForDispatch(ctx context.Context, id int64) (*domain.DispatchNotification, error) {
	row := r.db.QueryRow(ctx, `SELECT n.id, n.user_id, n.type, n.title, n.body, n.target_type,
			n.target_id, n.target_date, n.idempotency_key, n.read_at, n.created_at, u.push_notifications_enabled
		FROM notifications n JOIN users u ON u.id = n.user_id WHERE n.id = $1`, id)
	n, enabled, err := scanDispatch(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotificationNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("load notification %d for dispatch: %w", id, err)
	}
	return &domain.DispatchNotification{Notification: *n, PushEnabled: enabled}, nil
}

// GetSettings returns users.push_notifications_enabled.
func (r *notificationRepository) GetSettings(ctx context.Context, userID int64) (bool, error) {
	var enabled bool
	err := r.db.QueryRow(ctx,
		`SELECT push_notifications_enabled FROM users WHERE id = $1`, userID).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return false, domain.ErrNotificationNotFound
	}
	if err != nil {
		return false, fmt.Errorf("read notification settings of user %d: %w", userID, err)
	}
	return enabled, nil
}

// UpdateSettings stores the account push switch and returns the stored value.
func (r *notificationRepository) UpdateSettings(ctx context.Context, userID int64, enabled bool) (bool, error) {
	var stored bool
	err := r.db.QueryRow(ctx,
		`UPDATE users SET push_notifications_enabled = $2, updated_at = now() WHERE id = $1
		 RETURNING push_notifications_enabled`, userID, enabled).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return false, domain.ErrNotificationNotFound
	}
	if err != nil {
		return false, fmt.Errorf("update notification settings of user %d: %w", userID, err)
	}
	return stored, nil
}

func scanNotification(s rowScanner) (*domain.Notification, error) {
	var (
		n          domain.Notification
		kind       string
		targetType sql.NullString
		targetID   sql.NullInt64
		targetDate sql.NullTime
		readAt     sql.NullTime
	)
	if err := s.Scan(&n.ID, &n.UserID, &kind, &n.Title, &n.Body, &targetType, &targetID, &targetDate,
		&n.IdempotencyKey, &readAt, &n.CreatedAt); err != nil {
		return nil, err
	}
	n.Type = domain.NotificationType(kind)
	if targetType.Valid && targetID.Valid {
		target := &domain.Target{Type: targetType.String, ID: targetID.Int64}
		if targetDate.Valid {
			d := utcDate(targetDate.Time)
			target.Date = &d
		}
		n.Target = target
	}
	if readAt.Valid {
		v := readAt.Time
		n.ReadAt = &v
	}
	return &n, nil
}

func scanDispatch(s rowScanner) (*domain.Notification, bool, error) {
	var (
		n          domain.Notification
		kind       string
		targetType sql.NullString
		targetID   sql.NullInt64
		targetDate sql.NullTime
		readAt     sql.NullTime
		enabled    bool
	)
	if err := s.Scan(&n.ID, &n.UserID, &kind, &n.Title, &n.Body, &targetType, &targetID, &targetDate,
		&n.IdempotencyKey, &readAt, &n.CreatedAt, &enabled); err != nil {
		return nil, false, err
	}
	n.Type = domain.NotificationType(kind)
	if targetType.Valid && targetID.Valid {
		target := &domain.Target{Type: targetType.String, ID: targetID.Int64}
		if targetDate.Valid {
			d := utcDate(targetDate.Time)
			target.Date = &d
		}
		n.Target = target
	}
	if readAt.Valid {
		v := readAt.Time
		n.ReadAt = &v
	}
	return &n, enabled, nil
}
