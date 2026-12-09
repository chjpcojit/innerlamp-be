// Package fcm delivers push messages through FCM HTTP v1 with Application
// Default Credentials. Only this package imports the Google client; everything
// else goes through pkg/push.
package fcm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"chjpcoj.com.innerlamp/pkg/push"
)

const (
	// messagingScope is the only scope FCM HTTP v1 accepts.
	messagingScope = "https://www.googleapis.com/auth/firebase.messaging"
	defaultBaseURL = "https://fcm.googleapis.com"
	defaultTimeout = 5 * time.Second
	maxErrorBody   = 64 << 10
)

func init() {
	push.Register("fcm", func(cfg push.Config) (push.Sender, error) {
		return New(cfg)
	})
}

type sender struct {
	projectID string
	baseURL   string
	client    *http.Client
	timeout   time.Duration
	tokens    oauth2.TokenSource
}

// Option customizes a sender. The composition root uses none; tests inject the
// token source and HTTP client so no credential or network is needed.
type Option func(*sender)

// WithTokenSource supplies the OAuth2 token source (ADC in production).
func WithTokenSource(ts oauth2.TokenSource) Option {
	return func(s *sender) { s.tokens = ts }
}

// WithHTTPClient replaces the HTTP client (httptest in tests).
func WithHTTPClient(c *http.Client) Option {
	return func(s *sender) {
		if c != nil {
			s.client = c
		}
	}
}

// WithBaseURL replaces the FCM origin (httptest in tests).
func WithBaseURL(u string) Option {
	return func(s *sender) {
		if strings.TrimSpace(u) != "" {
			s.baseURL = strings.TrimRight(u, "/")
		}
	}
}

// New builds an FCM sender. It never opens a connection and never reads
// credentials: Connect does both, so a misconfigured dev process can still
// start with push disabled (C-3).
func New(cfg push.Config, opts ...Option) (push.Sender, error) {
	projectID := strings.TrimSpace(cfg.ProjectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: fcm project_id is empty", push.ErrPushDisabled)
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	s := &sender{
		projectID: projectID,
		baseURL:   defaultBaseURL,
		client:    &http.Client{Timeout: timeout},
		timeout:   timeout,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s, nil
}

// Connect resolves ADC. An injected token source (tests) is already connected.
func (s *sender) Connect(ctx context.Context) error {
	if s.tokens != nil {
		return nil
	}
	ts, err := google.DefaultTokenSource(ctx, messagingScope)
	if err != nil {
		return fmt.Errorf("%w: no application default credentials: %v", push.ErrPushDisabled, err)
	}
	s.tokens = ts
	return nil
}

// message is the FCM HTTP v1 request body.
type message struct {
	Message struct {
		Token        string            `json:"token"`
		Notification notificationBody  `json:"notification"`
		Data         map[string]string `json:"data,omitempty"`
	} `json:"message"`
}

type notificationBody struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// Send posts one message. Every failure wraps ErrInvalidToken or ErrTransient;
// no token, payload or credential is included in the error text.
func (s *sender) Send(ctx context.Context, m push.Message) (push.Result, error) {
	if s.tokens == nil {
		return push.Result{}, fmt.Errorf("%w: Connect was not called", push.ErrPushDisabled)
	}
	if strings.TrimSpace(m.Token) == "" {
		return push.Result{}, fmt.Errorf("%w: empty token", push.ErrInvalidToken)
	}

	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	tok, err := s.tokens.Token()
	if err != nil {
		return push.Result{}, fmt.Errorf("%w: credential refresh failed: %v", push.ErrTransient, err)
	}

	var body message
	body.Message.Token = m.Token
	body.Message.Notification = notificationBody{Title: m.Title, Body: m.Body}
	if len(m.Data) > 0 {
		body.Message.Data = make(map[string]string, len(m.Data))
		for k, v := range m.Data {
			body.Message.Data[k] = v
		}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return push.Result{}, fmt.Errorf("%w: encode message: %v", push.ErrTransient, err)
	}

	url := fmt.Sprintf("%s/v1/projects/%s/messages:send", s.baseURL, s.projectID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return push.Result{}, fmt.Errorf("%w: build request: %v", push.ErrTransient, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)

	resp, err := s.client.Do(req)
	if err != nil {
		return push.Result{}, fmt.Errorf("%w: %v", push.ErrTransient, err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	if resp.StatusCode == http.StatusOK {
		if readErr != nil {
			return push.Result{}, fmt.Errorf("%w: read response: %v", push.ErrTransient, readErr)
		}
		var ok struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(respBody, &ok); err != nil {
			// The message was accepted; a malformed id is not a delivery failure.
			return push.Result{}, nil
		}
		return push.Result{MessageID: ok.Name}, nil
	}

	return push.Result{}, classify(resp.StatusCode, respBody)
}

// classify maps an FCM error to the two classes the dispatcher acts on. Only a
// status/error code that names the registration token deletes it; a bare 404,
// a payload INVALID_ARGUMENT and every credential/quota/5xx error are transient
// and keep the token.
func classify(status int, body []byte) error {
	var parsed struct {
		Error struct {
			Status  string `json:"status"`
			Message string `json:"message"`
			Details []struct {
				ErrorCode       string `json:"errorCode"`
				FieldViolations []struct {
					Field       string `json:"field"`
					Description string `json:"description"`
				} `json:"fieldViolations"`
			} `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &parsed)

	if tokenInvalid(parsed.Error.Status, parsed.Error.Message, parsed.Error.Details) {
		return fmt.Errorf("%w: fcm status %s", push.ErrInvalidToken, statusNameOrCode(parsed.Error.Status, status))
	}
	return fmt.Errorf("%w: fcm status %s (http %d)", push.ErrTransient, statusNameOrCode(parsed.Error.Status, status), status)
}

// tokenInvalid is true only for an error the provider attributes to the
// registration token. INVALID_ARGUMENT is the ambiguous one: it is a token
// error only when FCM says so in details or names the registration token in
// the message; otherwise it is a payload/config bug and the token stays.
func tokenInvalid(status, message string, details []struct {
	ErrorCode       string `json:"errorCode"`
	FieldViolations []struct {
		Field       string `json:"field"`
		Description string `json:"description"`
	} `json:"fieldViolations"`
}) bool {
	if status == "UNREGISTERED" {
		return true
	}
	for _, d := range details {
		if d.ErrorCode == "UNREGISTERED" {
			return true
		}
		for _, v := range d.FieldViolations {
			field := strings.ToLower(v.Field)
			// Exact token field only: message.data.token is payload data, not the
			// registration address, and must not delete the token.
			if field == "message.token" || strings.HasPrefix(field, "message.token.") {
				return true
			}
		}
	}
	if status == "INVALID_ARGUMENT" {
		msg := strings.ToLower(message)
		return strings.Contains(msg, "registration token") || strings.Contains(msg, "requested entity was not found")
	}
	return false
}

func statusNameOrCode(name string, code int) string {
	if name != "" {
		return name
	}
	return fmt.Sprintf("http_%d", code)
}
