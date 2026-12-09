package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"chjpcoj.com.innerlamp/pkg/database"
	"chjpcoj.com.innerlamp/services/appService/domain"
)

const pushTokenColumns = `id, user_id, session_id, token, platform, device_name, created_at, last_seen_at`

type pushTokenRepository struct {
	db database.Database
}

// NewPushTokenRepository returns the Postgres-backed device-address adapter.
func NewPushTokenRepository(db database.Database) domain.PushTokenRepository {
	return &pushTokenRepository{db: db}
}

// UpsertWithCap registers in.Token in one transaction: the users row is locked
// first so two concurrent registrations of one account cannot both pass the
// cap, then the token is upserted (moving it from another account only when that
// account's session is revoked/expired; otherwise ErrPushTokenConflict) and the
// oldest rows above max are evicted.
func (r *pushTokenRepository) UpsertWithCap(ctx context.Context, in domain.PushTokenInput, max int) (*domain.PushToken, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}

	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var lockedID int64
	if err := tx.QueryRowContext(ctx,
		`SELECT id FROM users WHERE id = $1 FOR UPDATE`, in.UserID).Scan(&lockedID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotificationNotFound
		}
		return nil, fmt.Errorf("lock user %d: %w", in.UserID, err)
	}

	// Serialize every registration of this token, then refuse to steal an
	// address that still belongs to another account with a live session. Only a
	// signed-out/expired old session lets the row move (AC28b).
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, in.Token); err != nil {
		return nil, fmt.Errorf("lock push token: %w", err)
	}
	var ownerID int64
	var ownerSession string
	err = tx.QueryRowContext(ctx,
		`SELECT user_id, session_id FROM user_push_tokens WHERE token = $1`, in.Token).
		Scan(&ownerID, &ownerSession)
	switch {
	case err == nil && ownerID != in.UserID:
		active, err := sessionActive(ctx, tx, ownerID, ownerSession)
		if err != nil {
			return nil, err
		}
		if active {
			return nil, domain.ErrPushTokenConflict
		}
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return nil, fmt.Errorf("read push token owner: %w", err)
	}

	row := tx.QueryRowContext(ctx, `INSERT INTO user_push_tokens
			(user_id, session_id, token, platform, device_name)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (token) DO UPDATE SET
			user_id = EXCLUDED.user_id,
			session_id = EXCLUDED.session_id,
			platform = EXCLUDED.platform,
			device_name = EXCLUDED.device_name,
			last_seen_at = now()
		RETURNING `+pushTokenColumns,
		in.UserID, in.SessionID, in.Token, string(in.Platform), nullableStringPtr(in.DeviceName))
	stored, err := scanPushToken(row)
	if err != nil {
		// A missing session is a foreign-key violation; the wrapped error says
		// which constraint, and the use case answers 401 because the token's
		// session vanished between auth and this write.
		return nil, fmt.Errorf("register push token: %w", err)
	}

	if max > 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM user_push_tokens WHERE id IN (
				SELECT id FROM user_push_tokens WHERE user_id = $1
				ORDER BY last_seen_at DESC, id DESC OFFSET $2)`, in.UserID, max); err != nil {
			return nil, fmt.Errorf("evict oldest push tokens: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit: %w", err)
	}
	return stored, nil
}

// sessionActive reports whether the owner's session is still usable. The
// predicate runs in the database (now(), not the app clock) and is scoped to the
// user so a same-id session of another account cannot make the token live.
func sessionActive(ctx context.Context, tx *sql.Tx, userID int64, sessionID string) (bool, error) {
	var one int
	err := tx.QueryRowContext(ctx,
		`SELECT 1 FROM user_sessions
		 WHERE session_id = $1 AND user_id = $2 AND is_revoked = false AND expires_at > now()`,
		sessionID, userID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read push token session: %w", err)
	}
	return true, nil
}

// DeleteByToken removes the token only when it belongs to the user and reports
// whether a row was deleted. false is a valid idempotent answer.
func (r *pushTokenRepository) DeleteByToken(ctx context.Context, userID int64, token string) (bool, error) {
	res, err := r.db.Exec(ctx,
		`DELETE FROM user_push_tokens WHERE user_id = $1 AND token = $2`, userID, token)
	if err != nil {
		return false, fmt.Errorf("delete push token of user %d: %w", userID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("count deleted push tokens: %w", err)
	}
	return n > 0, nil
}

// DeleteByTokenID removes one token by row id, scoped to its owner.
func (r *pushTokenRepository) DeleteByTokenID(ctx context.Context, userID, id int64) (bool, error) {
	res, err := r.db.Exec(ctx,
		`DELETE FROM user_push_tokens WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return false, fmt.Errorf("delete push token %d of user %d: %w", id, userID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("count deleted push token: %w", err)
	}
	return n > 0, nil
}

// ListActiveByUser returns the user's tokens whose session is still usable:
// not revoked and not expired. Tokens of a signed-out session are pruned by
// PruneInactiveSessions, but this filter alone already stops push.
func (r *pushTokenRepository) ListActiveByUser(ctx context.Context, userID int64) ([]domain.PushToken, error) {
	rows, err := r.db.Query(ctx, `SELECT t.id, t.user_id, t.session_id, t.token, t.platform,
			t.device_name, t.created_at, t.last_seen_at
		FROM user_push_tokens t
		JOIN user_sessions s ON s.session_id = t.session_id AND s.user_id = t.user_id
		WHERE t.user_id = $1 AND s.is_revoked = false AND s.expires_at > now()
		ORDER BY t.id`, userID)
	if err != nil {
		return nil, fmt.Errorf("list push tokens of user %d: %w", userID, err)
	}
	defer func() { _ = rows.Close() }()

	var out []domain.PushToken
	for rows.Next() {
		t, err := scanPushToken(rows)
		if err != nil {
			return nil, fmt.Errorf("scan push token: %w", err)
		}
		out = append(out, *t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate push tokens: %w", err)
	}
	return out, nil
}

// PruneInactiveSessions deletes tokens whose session is revoked or expired and
// returns how many rows were removed.
func (r *pushTokenRepository) PruneInactiveSessions(ctx context.Context) (int64, error) {
	res, err := r.db.Exec(ctx, `DELETE FROM user_push_tokens t
		USING user_sessions s
		WHERE s.session_id = t.session_id AND (s.is_revoked = true OR s.expires_at <= now())`)
	if err != nil {
		return 0, fmt.Errorf("prune inactive push tokens: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("count pruned push tokens: %w", err)
	}
	return n, nil
}

func scanPushToken(s rowScanner) (*domain.PushToken, error) {
	var (
		t          domain.PushToken
		platform   string
		deviceName sql.NullString
	)
	if err := s.Scan(&t.ID, &t.UserID, &t.SessionID, &t.Token, &platform, &deviceName,
		&t.CreatedAt, &t.LastSeenAt); err != nil {
		return nil, err
	}
	t.Platform = domain.PushPlatform(platform)
	if deviceName.Valid {
		t.DeviceName = &deviceName.String
	}
	return &t, nil
}
