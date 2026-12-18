package api

import (
	"context"
	"errors"
	"net/http"

	"go.uber.org/zap"

	"moozo/internal/api/middleware"
	"moozo/internal/api/openapi/generated"
	"moozo/internal/app/command"
	"moozo/moozo"
)

func (h *Handler) Register(ctx context.Context, req *generated.RegisterRequest) (generated.RegisterRes, error) {
	u, err := h.app.Commands.RegisterUser.Execute(ctx, command.RegisterUser{
		Email:    req.Email,
		Password: req.Password,
		Role:     moozo.Role(req.Role),
	})
	switch {
	case errors.Is(err, command.ErrInvalidInput):
		return &generated.RegisterBadRequest{Code: generated.ErrorCodeInvalidRequest, ErrorMessage: err.Error()}, nil
	case errors.Is(err, moozo.ErrEmailTaken):
		return &generated.RegisterConflict{Code: generated.ErrorCodeEmailTaken, ErrorMessage: http.StatusText(http.StatusConflict)}, nil
	case errors.Is(err, command.ErrVerificationNotSent):
		// The account exists, so failing would make a retry hit 409; the user
		// can ask for another code instead.
		middleware.WithTrace(ctx, h.logger).Error("registered user without verification email",
			zap.Stringer("user_id", u.ID), zap.Error(err))
	case err != nil:
		return nil, err
	}

	res := userResponse(u)
	return &res, nil
}

func (h *Handler) Login(ctx context.Context, req *generated.LoginRequest) (generated.LoginRes, error) {
	res, err := h.app.Commands.Login.Execute(ctx, command.Login{
		Email:    req.Email,
		Password: req.Password,
	})
	switch {
	case errors.Is(err, command.ErrInvalidCredentials):
		return &generated.LoginUnauthorized{Code: generated.ErrorCodeInvalidCredentials, ErrorMessage: err.Error()}, nil
	case errors.Is(err, command.ErrEmailNotVerified):
		return &generated.LoginForbidden{Code: generated.ErrorCodeAccountNotVerified, ErrorMessage: err.Error()}, nil
	case err != nil:
		return nil, err
	}

	return &generated.Session{
		Token:     res.Token,
		ExpiresAt: res.Session.ExpiresAt,
		User:      userResponse(res.User),
	}, nil
}

func (h *Handler) Logout(ctx context.Context) (generated.LogoutRes, error) {
	s, ok := sessionFrom(ctx)
	if !ok {
		return nil, errors.New("logout: no session in context; is bearerAuth declared on the operation?")
	}
	if _, err := h.app.Commands.Logout.Execute(ctx, command.Logout{TokenHash: s.TokenHash}); err != nil {
		return nil, err
	}
	return &generated.LogoutNoContent{}, nil
}

func (h *Handler) VerifyEmail(ctx context.Context, req *generated.VerifyEmailRequest) (generated.VerifyEmailRes, error) {
	_, err := h.app.Commands.VerifyEmail.Execute(ctx, command.VerifyEmail{Email: req.Email, Code: req.Code})
	if errors.Is(err, command.ErrInvalidVerificationCode) {
		return &generated.Error{Code: generated.ErrorCodeInvalidCode, ErrorMessage: err.Error()}, nil
	}
	if err != nil {
		return nil, err
	}
	return &generated.VerifyEmailNoContent{}, nil
}

func (h *Handler) ResendVerification(ctx context.Context, req *generated.ResendVerificationRequest) (generated.ResendVerificationRes, error) {
	if _, err := h.app.Commands.ResendVerification.Execute(ctx, command.ResendVerification{Email: req.Email}); err != nil {
		return nil, err
	}
	return &generated.ResendVerificationAccepted{}, nil
}

func userResponse(u *moozo.User) generated.User {
	return generated.User{
		ID:        u.ID,
		Email:     u.Email,
		Role:      generated.Role(u.Role),
		Status:    generated.UserStatus(u.Status),
		CreatedAt: u.CreatedAt,
	}
}

func (h *Handler) ForgotPassword(ctx context.Context, req *generated.ForgotPasswordRequest) (generated.ForgotPasswordRes, error) {
	if _, err := h.app.Commands.ForgotPassword.Execute(ctx, command.ForgotPassword{Email: req.Email}); err != nil {
		return nil, err
	}
	return &generated.ForgotPasswordAccepted{}, nil
}

func (h *Handler) ResetPassword(ctx context.Context, req *generated.ResetPasswordRequest) (generated.ResetPasswordRes, error) {
	_, err := h.app.Commands.ResetPassword.Execute(ctx, command.ResetPassword{
		Email:       req.Email,
		Code:        req.Code,
		NewPassword: req.NewPassword,
	})
	switch {
	case errors.Is(err, command.ErrInvalidResetCode):
		return &generated.Error{Code: generated.ErrorCodeInvalidCode, ErrorMessage: err.Error()}, nil
	case errors.Is(err, command.ErrInvalidInput):
		return &generated.Error{Code: generated.ErrorCodeInvalidRequest, ErrorMessage: err.Error()}, nil
	case err != nil:
		return nil, err
	}
	return &generated.ResetPasswordNoContent{}, nil
}

func (h *Handler) ChangePassword(ctx context.Context, req *generated.ChangePasswordRequest) (generated.ChangePasswordRes, error) {
	s, ok := sessionFrom(ctx)
	if !ok {
		return nil, errors.New("change password: no session in context; is bearerAuth declared on the operation?")
	}
	_, err := h.app.Commands.ChangePassword.Execute(ctx, command.ChangePassword{
		UserID:          s.UserID,
		Session:         s.TokenHash,
		CurrentPassword: req.CurrentPassword,
		NewPassword:     req.NewPassword,
	})
	switch {
	case errors.Is(err, command.ErrWrongPassword):
		return &generated.ChangePasswordForbidden{Code: generated.ErrorCodeInvalidCredentials, ErrorMessage: err.Error()}, nil
	case errors.Is(err, command.ErrInvalidInput):
		return &generated.ChangePasswordBadRequest{Code: generated.ErrorCodeInvalidRequest, ErrorMessage: err.Error()}, nil
	case err != nil:
		return nil, err
	}
	return &generated.ChangePasswordNoContent{}, nil
}
