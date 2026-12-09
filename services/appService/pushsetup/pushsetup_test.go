package pushsetup

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"chjpcoj.com.innerlamp/pkg/logging"
	"chjpcoj.com.innerlamp/pkg/push"
	_ "chjpcoj.com.innerlamp/pkg/push/fcm" // registers the fcm driver for Connect
	"chjpcoj.com.innerlamp/services/appService/config"
)

func pushCfg(enabled bool) config.NotificationPushConfig {
	return config.NotificationPushConfig{Enabled: enabled, Provider: "fcm", ProjectID: "p", Timeout: config.Duration(5 * time.Second)}
}

// TestQA_Notification_DisabledPushLogsOnce is BUG-QA-NTF-01: exactly one line
// says push is off, with enabled=false, and the API keeps running on a no-op.
func TestQA_Notification_DisabledPushLogsOnce(t *testing.T) {
	logger := new(logging.MockLogger)
	logger.On("Info", "push disabled; using no-op sender", []any{"enabled", false}).Once()

	sender, err := Build(context.Background(), pushCfg(false), logger)

	require.NoError(t, err)
	require.NotNil(t, sender)
	logger.AssertExpectations(t)
	logger.AssertNumberOfCalls(t, "Info", 1)
}

func TestBuild_DisabledReturnsNoop(t *testing.T) {
	logger := new(logging.MockLogger)
	logger.On("Info", mock.Anything, mock.Anything).Once()
	sender, err := Build(context.Background(), pushCfg(false), logger)
	require.NoError(t, err)
	_, err = sender.Send(context.Background(), push.Message{Token: "t", Title: "x", Body: "y"})
	assert.NoError(t, err, "the no-op sender succeeds")
}

func TestBuild_EnabledWithoutProjectIsAnError(t *testing.T) {
	logger := new(logging.MockLogger)
	cfg := pushCfg(true)
	cfg.ProjectID = ""

	sender, err := Build(context.Background(), cfg, logger)

	assert.Nil(t, sender)
	assert.ErrorIs(t, err, push.ErrPushDisabled)
	logger.AssertNotCalled(t, "Info", mock.Anything, mock.Anything)
}

func TestBuild_EnabledWithoutCredentialIsAnError(t *testing.T) {
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "/nonexistent/credentials.json")
	logger := new(logging.MockLogger)
	_, err := Build(context.Background(), pushCfg(true), logger)
	require.Error(t, err, "missing ADC must be an error")
	assert.Contains(t, err.Error(), "credentials")
}
