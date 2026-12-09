// Package pushsetup builds the configured push sender the same way for the API
// service and the one-shot jobs. Disabled push is a no-op sender with exactly
// one log line; enabled push is fail-fast because a silently disabled sender
// would drop every notification while the API looks healthy.
package pushsetup

import (
	"context"
	"fmt"

	"chjpcoj.com.innerlamp/pkg/logging"
	"chjpcoj.com.innerlamp/pkg/push"
	"chjpcoj.com.innerlamp/services/appService/config"
)

// Build returns the sender for cfg. When push is disabled it logs
// "push disabled; using no-op sender" once and returns the no-op sender. When it
// is enabled, a missing provider/project or unavailable ADC is an error the
// caller must turn into a failed startup/run (AC52).
func Build(ctx context.Context, cfg config.NotificationPushConfig, logger logging.Logger) (push.Sender, error) {
	sender, err := push.New(push.Config{
		Enabled: cfg.Enabled, Provider: cfg.Provider,
		ProjectID: cfg.ProjectID, Timeout: cfg.Timeout.Duration(),
	})
	if !cfg.Enabled {
		if err != nil {
			return nil, fmt.Errorf("build no-op push sender: %w", err)
		}
		logger.Info("push disabled; using no-op sender", "enabled", false)
		return sender, nil
	}
	if err != nil {
		return nil, fmt.Errorf("push enabled but the sender cannot be built: %w", err)
	}
	if err := sender.Connect(ctx); err != nil {
		return nil, fmt.Errorf("push enabled but FCM credentials are unavailable: %w", err)
	}
	return sender, nil
}
