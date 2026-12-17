package command

import (
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/crypto/bcrypt"

	"moozo/moozo"
	"moozo/moozo/moozotest"
)

var errBoom = errors.New("boom")

// synctestEpoch is where time.Now starts inside a synctest bubble.
var synctestEpoch = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

func newRegister(repo *moozotest.Repository, mailer *moozotest.Mailer) RegisterUserHandler {
	return NewRegisterUserHandler(repo, repo, repo, mailer)
}

func TestRegisterUser(t *testing.T) {
	cases := map[string]RegisterUser{
		"organizer": {Email: "jane@example.com", Password: "correct horse", Role: moozo.RoleOrganizer},
		"provider":  {Email: "jane@example.com", Password: "correct horse", Role: moozo.RoleProvider},
		"email is normalized": {
			Email: "  Jane@Example.com ", Password: "correct horse", Role: moozo.RoleOrganizer,
		},
	}

	for name, cmd := range cases {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				repo, mailer := &moozotest.Repository{}, &moozotest.Mailer{}

				if _, err := newRegister(repo, mailer).Execute(t.Context(), cmd); err != nil {
					t.Fatalf("Execute() error = %v", err)
				}
				users := repo.Users()
				if len(users) != 1 {
					t.Fatalf("registered %d users, want 1", len(users))
				}
				assertRegistered(t, pending(cmd), users[0], repo)
				assertCodeSent(t, users[0], repo, mailer)
			})
		})
	}
}

func TestRegisterUserRejects(t *testing.T) {
	cases := map[string]struct {
		cmd     RegisterUser
		repoErr error
		wantErr error
	}{
		"admin role": {
			cmd:     RegisterUser{Email: "eve@example.com", Password: "password123", Role: moozo.RoleAdmin},
			wantErr: ErrRoleNotSelfService,
		},
		"unknown role": {
			cmd:     RegisterUser{Email: "eve@example.com", Password: "password123", Role: "root"},
			wantErr: ErrRoleNotSelfService,
		},
		"empty role": {
			cmd:     RegisterUser{Email: "eve@example.com", Password: "password123"},
			wantErr: ErrRoleNotSelfService,
		},
		// 40 characters, 80 bytes: passes the spec's maxLength, fails bcrypt.
		"password over 72 bytes": {
			cmd:     RegisterUser{Email: "jane@example.com", Password: strings.Repeat("é", 40), Role: moozo.RoleOrganizer},
			wantErr: ErrPasswordTooLong,
		},
		// Passes the spec's loose email format.
		"quoted local part": {
			cmd:     RegisterUser{Email: `"jane"@example.com`, Password: "password123", Role: moozo.RoleOrganizer},
			wantErr: ErrInvalidEmail,
		},
		"repository failure": {
			cmd:     RegisterUser{Email: "jane@example.com", Password: "password123", Role: moozo.RoleOrganizer},
			repoErr: errBoom,
			wantErr: errBoom,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			repo, mailer := &moozotest.Repository{Err: tc.repoErr}, &moozotest.Mailer{}

			_, err := newRegister(repo, mailer).Execute(t.Context(), tc.cmd)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Execute() error = %v, want %v", err, tc.wantErr)
			}
			if len(repo.Users()) != 0 || len(mailer.Sent()) != 0 {
				t.Error("rejected request registered a user or sent an email")
			}
		})
	}
}

// The account is created anyway; the user can ask for another code.
func TestRegisterUserMailFailure(t *testing.T) {
	repo, mailer := &moozotest.Repository{}, &moozotest.Mailer{Err: errBoom}

	_, err := newRegister(repo, mailer).Execute(t.Context(),
		RegisterUser{Email: "jane@example.com", Password: "password123", Role: moozo.RoleOrganizer})
	if !errors.Is(err, ErrSignupEmailNotSent) || !errors.Is(err, errBoom) {
		t.Fatalf("Execute() error = %v, want %v wrapping %v", err, ErrSignupEmailNotSent, errBoom)
	}
	if len(repo.Users()) != 1 {
		t.Error("account not created")
	}
}

// A taken email must look like success to the caller; only the email sent
// differs, and it goes to the address owner.
func TestRegisterUserEmailTaken(t *testing.T) {
	retry := RegisterUser{Email: "JANE@example.com", Password: "another password", Role: moozo.RoleProvider}

	t.Run("active account gets a notice, once per cooldown", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			repo, mailer := &moozotest.Repository{}, &moozotest.Mailer{}
			jane := newJane(t, repo)
			register := newRegister(repo, mailer)

			for range 3 {
				if _, err := register.Execute(t.Context(), retry); err != nil {
					t.Fatalf("Execute() error = %v, want nil", err)
				}
			}
			if got := mailer.SentSignupAttempts(); len(got) != 1 || got[0] != jane.Email {
				t.Fatalf("notices = %v, want one to %s", got, jane.Email)
			}
			time.Sleep(ResendCooldown)
			if _, err := register.Execute(t.Context(), retry); err != nil {
				t.Fatal(err)
			}
			if got := mailer.SentSignupAttempts(); len(got) != 2 {
				t.Errorf("after the cooldown: %d notices, want 2", len(got))
			}
			if users := repo.Users(); len(users) != 1 || users[0] != jane || len(mailer.Sent()) != 0 {
				t.Error("existing account was changed or duplicated, or a code was sent")
			}
		})
	})

	t.Run("pending account gets a new code, once per cooldown", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			repo, mailer := &moozotest.Repository{}, &moozotest.Mailer{}
			jane, _ := newPendingJane(t, repo)
			register := newRegister(repo, mailer)

			if _, err := register.Execute(t.Context(), retry); err != nil {
				t.Fatal(err)
			}
			if sent := mailer.Sent(); len(sent) != 0 {
				t.Fatalf("within the cooldown: sent %+v, want nothing", sent)
			}
			time.Sleep(ResendCooldown)
			if _, err := register.Execute(t.Context(), retry); err != nil {
				t.Fatal(err)
			}
			assertCodeSent(t, jane, repo, mailer)
			if len(mailer.SentSignupAttempts()) != 0 {
				t.Error("pending account got a signup notice")
			}
		})
	})

	t.Run("notice failure is reported as an unsent email", func(t *testing.T) {
		repo, mailer := &moozotest.Repository{}, &moozotest.Mailer{}
		newJane(t, repo)
		mailer.Err = errBoom
		if _, err := newRegister(repo, mailer).Execute(t.Context(), retry); !errors.Is(err, ErrSignupEmailNotSent) {
			t.Errorf("Execute() error = %v, want %v", err, ErrSignupEmailNotSent)
		}
	})
}

// pending is the CreateUser that RegisterUser runs for cmd.
func pending(cmd RegisterUser) CreateUser {
	return CreateUser{Email: cmd.Email, Password: cmd.Password, Role: cmd.Role, Status: moozo.StatusPending}
}

// assertCodeSent checks that u was emailed exactly one code, stored for
// VerificationCodeLifetime.
func assertCodeSent(t *testing.T, u *moozo.User, repo *moozotest.Repository, mailer *moozotest.Mailer) {
	t.Helper()

	sent := mailer.Sent()
	if len(sent) != 1 || sent[0].Email != u.Email {
		t.Fatalf("sent %+v, want one code to %s", sent, u.Email)
	}
	c := repo.VerificationCode(u.ID)
	if c == nil {
		t.Fatal("no verification code stored")
	}
	if c.CodeHash != moozo.HashVerificationCode(sent[0].Code) {
		t.Error("stored hash does not match the sent code")
	}
	if c.Attempts != 0 || !c.ExpiresAt.Equal(c.CreatedAt.Add(VerificationCodeLifetime)) {
		t.Errorf("code = %+v, want 0 attempts and a %v lifetime", c, VerificationCodeLifetime)
	}
}

// assertRegistered checks the user Execute built from cmd and handed to repo.
func assertRegistered(t *testing.T, cmd CreateUser, u *moozo.User, repo *moozotest.Repository) {
	t.Helper()

	if want := strings.ToLower(strings.TrimSpace(cmd.Email)); u.Email != want {
		t.Errorf("Email = %q, want %q", u.Email, want)
	}
	if u.Role != cmd.Role || u.Status != cmd.Status {
		t.Errorf("Role/Status = %q/%q, want %q/%q", u.Role, u.Status, cmd.Role, cmd.Status)
	}
	if u.ID.Version() != 7 {
		t.Errorf("ID %s is UUID v%d, want v7", u.ID, u.ID.Version())
	}
	if !u.CreatedAt.Equal(synctestEpoch) || !u.UpdatedAt.Equal(synctestEpoch) {
		t.Errorf("CreatedAt/UpdatedAt = %v/%v, want %v", u.CreatedAt, u.UpdatedAt, synctestEpoch)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(cmd.Password)); err != nil {
		t.Errorf("hash does not match password: %v", err)
	}
	if users := repo.Users(); len(users) != 1 || users[0] != u {
		t.Errorf("repository got %v, want the returned user", users)
	}
}
