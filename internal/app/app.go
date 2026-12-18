// Package app is the application layer. Transport handlers call a command
// (changes state) or a query (reads state); each one holds the use case's
// logic and calls one or more repositories.
package app

import (
	"moozo/internal/app/command"
	"moozo/internal/app/query"
	"moozo/moozo"
)

type Application struct {
	Commands Commands
	Queries  Queries
}

type Commands struct {
	RegisterUser CommandHandler[command.RegisterUser, struct{}]
	Login        CommandHandler[command.Login, *command.LoginResult]
	Logout       CommandHandler[command.Logout, struct{}]

	VerifyEmail        CommandHandler[command.VerifyEmail, struct{}]
	ResendVerification CommandHandler[command.ResendVerification, struct{}]

	ForgotPassword CommandHandler[command.ForgotPassword, struct{}]
	ResetPassword  CommandHandler[command.ResetPassword, struct{}]
	ChangePassword CommandHandler[command.ChangePassword, struct{}]
}

type Queries struct {
	Authenticate QueryHandler[query.Authenticate, *moozo.Session]
}

func New(
	users moozo.UserRepository,
	sessions moozo.SessionRepository,
	codes moozo.VerificationCodeRepository,
	resetCodes moozo.PasswordResetCodeRepository,
	limiter moozo.RateLimiter,
	mailer moozo.Mailer,
) Application {
	return Application{
		Commands: Commands{
			RegisterUser: command.NewRegisterUserHandler(users, codes, limiter, mailer),
			Login:        command.NewLoginHandler(users, sessions),
			Logout:       command.NewLogoutHandler(sessions),

			VerifyEmail:        command.NewVerifyEmailHandler(users, codes),
			ResendVerification: command.NewResendVerificationHandler(users, codes, mailer),

			ForgotPassword: command.NewForgotPasswordHandler(users, resetCodes, mailer),
			ResetPassword:  command.NewResetPasswordHandler(users, sessions, resetCodes),
			ChangePassword: command.NewChangePasswordHandler(users, sessions),
		},
		Queries: Queries{
			Authenticate: query.NewAuthenticateHandler(sessions),
		},
	}
}
