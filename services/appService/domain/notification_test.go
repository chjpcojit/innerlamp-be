package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func validNewNotification() NewNotification {
	targetType := "memorial"
	targetID := int64(7)
	date := time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)
	return NewNotification{
		UserID: 1, Type: NotificationTypeMemorialReminder,
		Title: "Giỗ ông nội", Body: "Ngày mai là giỗ ông nội.",
		TargetType: &targetType, TargetID: &targetID, TargetDate: &date,
		IdempotencyKey: "memorial:7:2026-11-23",
	}
}

func TestNotificationLimits(t *testing.T) {
	if err := validNewNotification().Validate(); err != nil {
		t.Fatalf("valid notification rejected: %v", err)
	}

	cases := map[string]func(*NewNotification){
		"no user":              func(n *NewNotification) { n.UserID = 0 },
		"blank type":           func(n *NewNotification) { n.Type = " " },
		"unknown type":         func(n *NewNotification) { n.Type = "promo" },
		"blank title":          func(n *NewNotification) { n.Title = " \t " },
		"title too long":       func(n *NewNotification) { n.Title = strings.Repeat("a", 121) },
		"blank body":           func(n *NewNotification) { n.Body = "" },
		"body too long":        func(n *NewNotification) { n.Body = strings.Repeat("a", 501) },
		"missing key":          func(n *NewNotification) { n.IdempotencyKey = "" },
		"key too long":         func(n *NewNotification) { n.IdempotencyKey = strings.Repeat("a", 201) },
		"target type only":     func(n *NewNotification) { n.TargetID = nil },
		"target id only":       func(n *NewNotification) { n.TargetType = nil },
		"date without target":  func(n *NewNotification) { n.TargetType, n.TargetID = nil, nil },
		"blank target type":    func(n *NewNotification) { s := " "; n.TargetType = &s },
		"target type too long": func(n *NewNotification) { s := strings.Repeat("a", 33); n.TargetType = &s },
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			n := validNewNotification()
			edit(&n)
			err := n.Validate()
			if !errors.Is(err, ErrInvalidNotification) {
				t.Fatalf("Validate() error = %v, want ErrInvalidNotification", err)
			}
		})
	}
}

func TestPushTokenValidation(t *testing.T) {
	valid := func() PushTokenInput {
		return PushTokenInput{UserID: 1, SessionID: "s1", Token: "fcm-token", Platform: PushPlatformIOS}
	}
	if in := valid(); in.Validate() != nil {
		t.Fatalf("valid token rejected: %v", in.Validate())
	}

	cases := map[string]func(*PushTokenInput){
		"no user":          func(in *PushTokenInput) { in.UserID = 0 },
		"no session":       func(in *PushTokenInput) { in.SessionID = " " },
		"session too long": func(in *PushTokenInput) { in.SessionID = strings.Repeat("a", 65) },
		"blank token":      func(in *PushTokenInput) { in.Token = "  " },
		"token too long":   func(in *PushTokenInput) { in.Token = strings.Repeat("a", 513) },
		"bad platform":     func(in *PushTokenInput) { in.Platform = "web" },
		"device too long":  func(in *PushTokenInput) { s := strings.Repeat("a", 129); in.DeviceName = &s },
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			in := valid()
			edit(&in)
			if err := in.Validate(); !errors.Is(err, ErrInvalidPushToken) {
				t.Fatalf("Validate() error = %v, want ErrInvalidPushToken", err)
			}
		})
	}

	blank := "   "
	in := valid()
	in.DeviceName = &blank
	if err := in.Validate(); err != nil {
		t.Fatalf("blank device name rejected: %v", err)
	}
	if in.DeviceName != nil {
		t.Fatalf("blank device_name = %q, want nil", *in.DeviceName)
	}
}
