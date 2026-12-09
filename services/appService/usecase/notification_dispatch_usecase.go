package usecase

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"chjpcoj.com.innerlamp/pkg/logging"
	"chjpcoj.com.innerlamp/pkg/push"
	"chjpcoj.com.innerlamp/services/appService/domain"
)

// NotificationDispatcher delivers a committed notification to the owner's
// active devices. It is best-effort: a failed push never changes the inbox row
// and never fails the producer's committed transaction.
type NotificationDispatcher struct {
	notifications domain.NotificationRepository
	tokens        domain.PushTokenRepository
	sender        push.Sender
	logger        logging.Logger
	timeout       time.Duration
}

// NewNotificationDispatcher wires the dispatcher. timeout bounds one Send; a
// non-positive value uses 5s.
func NewNotificationDispatcher(notifications domain.NotificationRepository, tokens domain.PushTokenRepository,
	sender push.Sender, logger logging.Logger, timeout time.Duration) *NotificationDispatcher {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	return &NotificationDispatcher{
		notifications: notifications, tokens: tokens, sender: sender, logger: logger, timeout: timeout,
	}
}

// Dispatch sends notificationID to every active token of its owner. It returns
// nil after every token has a result; only a load failure is returned, and the
// producer only logs it.
func (d *NotificationDispatcher) Dispatch(ctx context.Context, notificationID int64) error {
	due, err := d.notifications.GetForDispatch(ctx, notificationID)
	if err != nil {
		return fmt.Errorf("dispatch notification %d: load: %w", notificationID, err)
	}
	if !due.PushEnabled {
		return nil
	}

	tokens, err := d.tokens.ListActiveByUser(ctx, due.UserID)
	if err != nil {
		return fmt.Errorf("dispatch notification %d: tokens: %w", notificationID, err)
	}
	if len(tokens) == 0 {
		return nil
	}

	msg := push.Message{Title: due.Title, Body: due.Body, Data: dispatchData(due.Notification)}
	for _, tok := range tokens {
		sendCtx, cancel := context.WithTimeout(ctx, d.timeout)
		_, sendErr := d.sender.Send(sendCtx, push.Message{
			Token: tok.Token, Title: msg.Title, Body: msg.Body, Data: msg.Data,
		})
		cancel()

		if sendErr == nil {
			continue
		}
		// Only a token-attributed rejection deletes the address. A payload/
		// configuration error or a transient failure keeps it for the next run.
		if errors.Is(sendErr, push.ErrInvalidToken) {
			if _, delErr := d.tokens.DeleteByTokenID(ctx, due.UserID, tok.ID); delErr != nil {
				d.logger.WithContext(ctx).WithError(delErr).Warn("could not delete an invalid push token",
					"notification_id", notificationID, "user_id", due.UserID, "token_id", tok.ID)
			}
		}
		// No token, title or body in the log (C-6).
		d.logger.WithContext(ctx).WithError(sendErr).Warn("push delivery failed",
			"notification_id", notificationID, "user_id", due.UserID, "token_id", tok.ID,
			"result", "failed", "error_code", push.ErrorCode(sendErr))
	}
	return nil
}

// dispatchData is the FCM data map. target_* keys are omitted entirely when the
// notification has no target (Q-A2); every value is a string.
func dispatchData(n domain.Notification) map[string]string {
	data := map[string]string{
		"notification_id": strconv.FormatInt(n.ID, 10),
		"type":            string(n.Type),
	}
	if n.Target != nil {
		data["target_type"] = n.Target.Type
		data["target_id"] = strconv.FormatInt(n.Target.ID, 10)
		if n.Target.Date != nil {
			data["target_date"] = n.Target.Date.Format(time.DateOnly)
		}
	}
	return data
}
