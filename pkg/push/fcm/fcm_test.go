package fcm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	"chjpcoj.com.innerlamp/pkg/push"
)

func testConfig() push.Config {
	return push.Config{Enabled: true, Provider: "fcm", ProjectID: "test-project", Timeout: time.Second}
}

func staticTokens() oauth2.TokenSource {
	return oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "test-token"})
}

func TestFCM_SendSuccess(t *testing.T) {
	var gotPath, gotAuth string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(raw, &body))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"name":"projects/test-project/messages/1"}`))
	}))
	defer srv.Close()

	s, err := New(testConfig(), WithBaseURL(srv.URL), WithTokenSource(staticTokens()))
	require.NoError(t, err)
	require.NoError(t, s.Connect(context.Background()))

	res, err := s.Send(context.Background(), push.Message{
		Token: "device-1", Title: "Giỗ", Body: "Ngày mai là giỗ.",
		Data: map[string]string{"notification_id": "11", "type": "memorial_reminder"},
	})
	require.NoError(t, err)
	assert.Equal(t, "projects/test-project/messages/1", res.MessageID)
	assert.Equal(t, "/v1/projects/test-project/messages:send", gotPath)
	assert.Equal(t, "Bearer test-token", gotAuth)

	msg := body["message"].(map[string]any)
	assert.Equal(t, "device-1", msg["token"])
	notification := msg["notification"].(map[string]any)
	assert.Equal(t, "Giỗ", notification["title"])
	data := msg["data"].(map[string]any)
	assert.Equal(t, "11", data["notification_id"])
}

func TestFCM_ErrorClassification(t *testing.T) {
	cases := map[string]struct {
		status int
		body   string
		want   error
	}{
		"unregistered top-level":                         {http.StatusNotFound, `{"error":{"status":"NOT_FOUND","details":[{"errorCode":"UNREGISTERED"}]}}`, push.ErrInvalidToken},
		"bare not found":                                 {http.StatusNotFound, `{"error":{"status":"NOT_FOUND"}}`, push.ErrTransient},
		"payload invalid argument":                       {http.StatusBadRequest, `{"error":{"status":"INVALID_ARGUMENT","message":"bad payload"}}`, push.ErrTransient},
		"invalid argument with unregistered detail":      {http.StatusBadRequest, `{"error":{"status":"INVALID_ARGUMENT","details":[{"errorCode":"UNREGISTERED"}]}}`, push.ErrInvalidToken},
		"invalid argument with token field":              {http.StatusBadRequest, `{"error":{"status":"INVALID_ARGUMENT","details":[{"fieldViolations":[{"field":"message.token"}]}]}}`, push.ErrInvalidToken},
		"invalid argument naming the registration token": {http.StatusBadRequest, `{"error":{"status":"INVALID_ARGUMENT","message":"The registration token is not a valid FCM registration token"}}`, push.ErrInvalidToken},
		"server error":                                   {http.StatusServiceUnavailable, `{"error":{"status":"UNAVAILABLE"}}`, push.ErrTransient},
		"too many requests":                              {http.StatusTooManyRequests, `{"error":{"status":"QUOTA_EXCEEDED"}}`, push.ErrTransient},
		"unauthenticated":                                {http.StatusUnauthorized, `{"error":{"status":"UNAUTHENTICATED"}}`, push.ErrTransient},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			s, err := New(testConfig(), WithBaseURL(srv.URL), WithTokenSource(staticTokens()))
			require.NoError(t, err)
			require.NoError(t, s.Connect(context.Background()))

			_, err = s.Send(context.Background(), push.Message{Token: "very-secret-token", Title: "x", Body: "y"})
			assert.ErrorIs(t, err, tc.want)
			assert.NotContains(t, err.Error(), "very-secret-token", "the token never appears in the error")
		})
	}
}

func TestFCM_TimeoutIsTransient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(100 * time.Millisecond)
	}))
	defer srv.Close()

	cfg := testConfig()
	cfg.Timeout = 10 * time.Millisecond
	s, err := New(cfg, WithBaseURL(srv.URL), WithTokenSource(staticTokens()))
	require.NoError(t, err)

	_, err = s.Send(context.Background(), push.Message{Token: "t", Title: "x", Body: "y"})
	assert.ErrorIs(t, err, push.ErrTransient)
}

func TestFCM_DisabledAndMissingConfig(t *testing.T) {
	cfg := testConfig()
	cfg.ProjectID = ""
	_, err := New(cfg)
	assert.ErrorIs(t, err, push.ErrPushDisabled, "an enabled fcm config needs a project id")

	s, err := New(testConfig(), WithBaseURL("http://127.0.0.1:1"))
	require.NoError(t, err)
	// Connect is not called: Send must not panic or try the network.
	_, err = s.Send(context.Background(), push.Message{Token: "t", Title: "x", Body: "y"})
	assert.ErrorIs(t, err, push.ErrPushDisabled)
}

func TestFCM_RegistryDisabledReturnsNoop(t *testing.T) {
	s, err := push.New(push.Config{Enabled: false})
	require.NoError(t, err)
	_, err = s.Send(context.Background(), push.Message{Token: "t", Title: "x", Body: "y"})
	assert.NoError(t, err)

	_, err = push.New(push.Config{Enabled: true, Provider: "missing"})
	assert.ErrorIs(t, err, push.ErrPushDisabled)
}

func TestFCM_ConnectFailsWithoutADC(t *testing.T) {
	// No ADC in this environment; a missing credential is ErrPushDisabled, not a
	// panic, and it does not need a network call.
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "/nonexistent/credentials.json")
	s, err := New(testConfig())
	require.NoError(t, err)
	err = s.Connect(context.Background())
	assert.True(t, errors.Is(err, push.ErrPushDisabled))
}

// TestQA_FCM_TokenFieldClassification is the exact evidence cited by D-06/F-06:
// only the registration-token field deletes the address; a payload field named
// message.data.token must stay transient.
func TestQA_FCM_TokenFieldClassification(t *testing.T) {
	cases := map[string]struct {
		body string
		want error
	}{
		"registration token field": {
			body: `{"error":{"code":400,"status":"INVALID_ARGUMENT","details":[{"@type":"type.googleapis.com/google.rpc.BadRequest","fieldViolations":[{"field":"message.token","description":"Invalid registration token"}]}]}}`,
			want: push.ErrInvalidToken,
		},
		"payload data token field": {
			body: `{"error":{"code":400,"status":"INVALID_ARGUMENT","details":[{"@type":"type.googleapis.com/google.rpc.BadRequest","fieldViolations":[{"field":"message.data.token","description":"Invalid value"}]}]}}`,
			want: push.ErrTransient,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := classify(http.StatusBadRequest, []byte(tc.body))
			assert.ErrorIs(t, err, tc.want)
		})
	}
}
