// Package push is the provider-agnostic push boundary. A driver registers a
// factory here (pkg/push/fcm does it in init), and the composition root calls
// New with the runtime config. Nothing in this package knows about FCM.
package push

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var (
	// ErrPushDisabled — push is configured off, or the driver is missing the
	// configuration/credentials it needs. A disabled sender is not a startup
	// failure by itself; the composition root logs once.
	ErrPushDisabled = errors.New("push is disabled")

	// ErrInvalidToken — the address is no longer valid (FCM UNREGISTERED or a
	// token-attributed INVALID_ARGUMENT). Dispatch deletes that token row.
	ErrInvalidToken = errors.New("push token is no longer valid")

	// ErrTransient — a temporary failure: network, timeout, 5xx, 429 or a
	// credential refresh error. Dispatch keeps the token and logs.
	ErrTransient = errors.New("push delivery failed temporarily")
)

// Message is one notification to one device.
type Message struct {
	Token string
	Title string
	Body  string
	// Data is every value as a string, as FCM requires. Callers omit target_*
	// keys entirely when the notification has no target.
	Data map[string]string
}

// Result is what the provider reported for one accepted message.
type Result struct {
	// MessageID is the provider's id for the accepted message, when it returns
	// one. It is not stored.
	MessageID string
}

// Sender delivers one message at a time. Connect resolves credentials; Send
// never does network setup beyond sending.
type Sender interface {
	// Connect resolves credentials. It is called once at startup when push is
	// enabled; a constructor never opens a connection (C-3).
	Connect(ctx context.Context) error
	// Send delivers m. Errors wrap ErrInvalidToken or ErrTransient so the
	// caller can decide whether to delete the token or retry later.
	Send(ctx context.Context, m Message) (Result, error)
}

// Config is the runtime push configuration shared by every driver.
type Config struct {
	Enabled   bool
	Provider  string
	ProjectID string
	Timeout   time.Duration
}

// Factory builds one configured driver. Drivers must not open a connection in
// the factory; Connect does that.
type Factory func(cfg Config) (Sender, error)

var factories = map[string]Factory{}

// Register adds a driver under name. It panics on an empty or duplicate name,
// like database/sql's driver registry: this is a programming error at startup.
func Register(name string, f Factory) {
	if name == "" {
		panic("push: Register with an empty name")
	}
	if f == nil {
		panic("push: Register with a nil factory")
	}
	if _, dup := factories[name]; dup {
		panic("push: Register called twice for " + name)
	}
	factories[name] = f
}

// New returns the configured sender. Disabled push returns a no-op sender, so
// callers never branch on it; an enabled config naming an unregistered driver
// is a configuration error.
func New(cfg Config) (Sender, error) {
	if !cfg.Enabled {
		return noopSender{}, nil
	}
	f, ok := factories[cfg.Provider]
	if !ok {
		return nil, fmt.Errorf("%w: push provider %q is not registered", ErrPushDisabled, cfg.Provider)
	}
	return f(cfg)
}

// IsDisabled reports whether err means "push cannot deliver", so a caller can
// log once and continue instead of failing the notification.
func IsDisabled(err error) bool { return errors.Is(err, ErrPushDisabled) }

// noopSender is what New returns when push is disabled. Send succeeds so a
// caller that forgot to check Enabled does not fail the inbox write.
type noopSender struct{}

func (noopSender) Connect(context.Context) error { return nil }

func (noopSender) Send(context.Context, Message) (Result, error) { return Result{}, nil }

// ErrorCode is the stable class for a dispatcher log line. It never includes a
// token, title or body.
func ErrorCode(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrInvalidToken):
		return "invalid_token"
	case errors.Is(err, ErrTransient):
		return "transient"
	case errors.Is(err, ErrPushDisabled):
		return "disabled"
	default:
		return "unknown"
	}
}
