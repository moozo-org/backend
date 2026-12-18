package moozotest

import (
	"context"
	"sync"

	"moozo/moozo"
)

// SentCode is a code a Mailer was asked to send.
type SentCode struct {
	Email string
	Code  string
}

// Mailer is a moozo.Mailer that records what it sends. The zero value is
// ready to use.
type Mailer struct {
	// Err, when set, is returned by every method, to simulate an outage.
	Err error

	mu       sync.Mutex
	sent     []SentCode
	resets   []SentCode
	attempts []string
}

var _ moozo.Mailer = (*Mailer)(nil)

func (m *Mailer) SendVerificationCode(_ context.Context, email, code string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	m.sent = append(m.sent, SentCode{Email: email, Code: code})
	return nil
}

// Sent returns the verification codes sent, oldest first.
func (m *Mailer) Sent() []SentCode {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]SentCode(nil), m.sent...)
}

func (m *Mailer) SendPasswordResetCode(_ context.Context, email, code string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	m.resets = append(m.resets, SentCode{Email: email, Code: code})
	return nil
}

// SentResets returns the password-reset codes sent, oldest first.
func (m *Mailer) SentResets() []SentCode {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]SentCode(nil), m.resets...)
}

func (m *Mailer) SendSignupAttempt(_ context.Context, email string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	m.attempts = append(m.attempts, email)
	return nil
}

// SentSignupAttempts returns the addresses told of a signup attempt, oldest
// first.
func (m *Mailer) SentSignupAttempts() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.attempts...)
}
