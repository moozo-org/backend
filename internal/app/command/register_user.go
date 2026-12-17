package command

import (
	"context"
	"errors"
	"fmt"

	"moozo/moozo"
)

// ErrInvalidInput is wrapped by every error caused by the caller's input,
// so transports can map them all to one response.
var ErrInvalidInput = errors.New("invalid input")

var (
	// ErrRoleNotSelfService is returned when the requested role, such as
	// admin, cannot be granted through sign-up.
	ErrRoleNotSelfService = fmt.Errorf("%w: role cannot be self-assigned", ErrInvalidInput)

	// ErrPasswordTooLong is returned when the password exceeds bcrypt's
	// 72-byte limit, which a character-count check can miss.
	ErrPasswordTooLong = fmt.Errorf("%w: password must be at most 72 bytes", ErrInvalidInput)
)

type RegisterUser struct {
	Email    string
	Password string
	Role     moozo.Role
}

// ErrSignupEmailNotSent is returned when sign-up went through but its email
// could not be sent. Callers answer as if it had been: failing would tell a
// taken email from a new one, and the user can ask for another code.
var ErrSignupEmailNotSent = errors.New("sign-up email not sent")

type RegisterUserHandler struct {
	create  CreateUserHandler
	users   moozo.UserRepository
	send    sendVerificationCode
	limiter moozo.RateLimiter
	mailer  moozo.Mailer
}

func NewRegisterUserHandler(users moozo.UserRepository, codes moozo.VerificationCodeRepository, limiter moozo.RateLimiter, mailer moozo.Mailer) RegisterUserHandler {
	return RegisterUserHandler{
		create:  NewCreateUserHandler(users),
		users:   users,
		send:    sendVerificationCode{codes: codes, mailer: mailer},
		limiter: limiter,
		mailer:  mailer,
	}
}

// Execute succeeds the same way whether or not the email is taken, so sign-up
// does not reveal which emails have accounts; only the email sent differs. A
// new address gets a pending account and a verification code, a pending
// account a new code, and an active account a notice that someone tried to
// sign up with it. Both paths hash the password, so timing does not tell them
// apart either. Each email is sent at most once per ResendCooldown.
func (h RegisterUserHandler) Execute(ctx context.Context, cmd RegisterUser) (struct{}, error) {
	if !cmd.Role.IsSelfService() {
		return struct{}{}, fmt.Errorf("%w: %q", ErrRoleNotSelfService, cmd.Role)
	}

	u, err := h.create.Execute(ctx, CreateUser{
		Email:    cmd.Email,
		Password: cmd.Password,
		Role:     cmd.Role,
		Status:   moozo.StatusPending,
	})
	switch {
	case errors.Is(err, moozo.ErrEmailTaken):
		err = h.emailTaken(ctx, cmd.Email)
	case err != nil:
		return struct{}{}, err
	default:
		err = h.send.send(ctx, u)
	}
	if err != nil {
		return struct{}{}, fmt.Errorf("%w: %w", ErrSignupEmailNotSent, err)
	}
	return struct{}{}, nil
}

func (h RegisterUserHandler) emailTaken(ctx context.Context, email string) error {
	u, err := findUserByEmail(ctx, h.users, email)
	if errors.Is(err, moozo.ErrUserNotFound) {
		return nil // deleted between the insert and the lookup
	}
	if err != nil {
		return fmt.Errorf("find user: %w", err)
	}

	if u.Status == moozo.StatusPending {
		return h.send.resend(ctx, u)
	}
	ok, _, err := h.limiter.Allow(ctx, "signup-attempt:"+u.Email, 1, ResendCooldown)
	if err != nil || !ok {
		return err
	}
	if err := h.mailer.SendSignupAttempt(ctx, u.Email); err != nil {
		return fmt.Errorf("send signup attempt: %w", err)
	}
	return nil
}
