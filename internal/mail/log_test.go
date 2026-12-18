package mail

import (
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestLogSendCode(t *testing.T) {
	cases := map[string]struct {
		send    func(l Log) error
		message string
	}{
		"verification": {
			send:    func(l Log) error { return l.SendVerificationCode(t.Context(), "jane@example.com", "042917") },
			message: "verification code (not emailed: BREVO_API_KEY is unset)",
		},
		"password reset": {
			send:    func(l Log) error { return l.SendPasswordResetCode(t.Context(), "jane@example.com", "042917") },
			message: "password reset code (not emailed: BREVO_API_KEY is unset)",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			core, logs := observer.New(zap.InfoLevel)
			if err := tc.send(NewLog(zap.New(core))); err != nil {
				t.Fatalf("send: %v", err)
			}

			entries := logs.All()
			if len(entries) != 1 {
				t.Fatalf("logged %d entries, want 1", len(entries))
			}
			e := entries[0]
			if e.Message != tc.message {
				t.Errorf("message = %q, want %q", e.Message, tc.message)
			}
			fields := e.ContextMap()
			if fields["email"] != "jane@example.com" || fields["code"] != "042917" {
				t.Errorf("fields = %v, want the email and the code", fields)
			}
		})
	}
}

func TestLogSendSignupAttempt(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)
	if err := NewLog(zap.New(core)).SendSignupAttempt(t.Context(), "jane@example.com"); err != nil {
		t.Fatalf("send: %v", err)
	}
	if entries := logs.All(); len(entries) != 1 || entries[0].ContextMap()["email"] != "jane@example.com" {
		t.Errorf("entries = %+v, want one naming jane@example.com", entries)
	}
}
