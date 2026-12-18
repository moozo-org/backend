package command

import (
	"context"
	"errors"
	"fmt"
	"time"

	"moozo/moozo"
)

// ResendCooldown is the minimum time between two codes sent to one user, so
// the endpoint cannot be used to flood an inbox.
const ResendCooldown = time.Minute

type ResendVerification struct {
	Email string
}

type ResendVerificationHandler struct {
	users moozo.UserRepository
	send  sendVerificationCode
}

func NewResendVerificationHandler(users moozo.UserRepository, codes moozo.VerificationCodeRepository, mailer moozo.Mailer) ResendVerificationHandler {
	return ResendVerificationHandler{
		users: users,
		send:  sendVerificationCode{codes: codes, mailer: mailer},
	}
}

// Execute emails a new code to a pending user, replacing the previous one. It
// also succeeds, sending nothing, for an unknown email, an active account or
// within ResendCooldown of the last code, so the response reveals nothing.
func (h ResendVerificationHandler) Execute(ctx context.Context, cmd ResendVerification) (struct{}, error) {
	u, err := findUserByEmail(ctx, h.users, cmd.Email)
	if errors.Is(err, moozo.ErrUserNotFound) {
		return struct{}{}, nil
	}
	if err != nil {
		return struct{}{}, fmt.Errorf("find user: %w", err)
	}
	if u.Status != moozo.StatusPending {
		return struct{}{}, nil
	}

	return struct{}{}, h.send.resend(ctx, u)
}
