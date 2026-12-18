package command

import (
	"errors"
	"testing"
	"testing/synctest"

	"moozo/moozo"
	"moozo/moozo/moozotest"
)

func TestCreateUser(t *testing.T) {
	// Validation and normalization are covered through RegisterUser, which
	// delegates here; this only checks the role restriction is not applied.
	for _, role := range moozo.Roles {
		t.Run(string(role), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				repo := &moozotest.Repository{}
				cmd := CreateUser{Email: "jane@example.com", Password: "correct horse", Role: role, Status: moozo.StatusActive}

				u, err := NewCreateUserHandler(repo).Execute(t.Context(), cmd)
				if err != nil {
					t.Fatalf("Execute() error = %v", err)
				}
				assertRegistered(t, cmd, u, repo)
			})
		})
	}
}

func TestCreateUserEmailTaken(t *testing.T) {
	repo := &moozotest.Repository{}
	if err := repo.Register(t.Context(), &moozo.User{Email: "jane@example.com"}); err != nil {
		t.Fatal(err)
	}

	_, err := NewCreateUserHandler(repo).Execute(t.Context(),
		CreateUser{Email: "Jane@example.com", Password: "password123", Role: moozo.RoleAdmin})
	if !errors.Is(err, moozo.ErrEmailTaken) {
		t.Fatalf("Execute() error = %v, want %v", err, moozo.ErrEmailTaken)
	}
}

// Every spelling of one mailbox must map to the same account; the spec's
// email format alone accepts all of these.
func TestCreateUserOneAccountPerMailbox(t *testing.T) {
	for _, email := range []string{
		"JANE@example.com",
		"jane@example.com.",
		"jane@example\u3002com",
		"jane@ｅｘａｍｐｌｅ.com",
	} {
		t.Run(email, func(t *testing.T) {
			repo := &moozotest.Repository{}
			newJane(t, repo)

			_, err := NewCreateUserHandler(repo).Execute(t.Context(),
				CreateUser{Email: email, Password: "password123", Role: moozo.RoleProvider, Status: moozo.StatusActive})
			if !errors.Is(err, moozo.ErrEmailTaken) {
				t.Fatalf("Execute() error = %v, want %v", err, moozo.ErrEmailTaken)
			}
		})
	}
}

func TestCreateUserRejectsAmbiguousEmail(t *testing.T) {
	for _, email := range []string{`"jane"@example.com`, "jane\u200b@example.com", "jane@localhost"} {
		t.Run(email, func(t *testing.T) {
			repo := &moozotest.Repository{}
			_, err := NewCreateUserHandler(repo).Execute(t.Context(),
				CreateUser{Email: email, Password: "password123", Role: moozo.RoleProvider, Status: moozo.StatusActive})
			if !errors.Is(err, ErrInvalidEmail) || !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("Execute() error = %v, want %v", err, ErrInvalidEmail)
			}
			if len(repo.Users()) != 0 {
				t.Error("user registered")
			}
		})
	}
}

// Lookups normalize too, so the account is found whatever the spelling, and
// an invalid email behaves like an unknown one.
func TestLoginNormalizesEmail(t *testing.T) {
	repo := &moozotest.Repository{}
	newJane(t, repo)
	login := NewLoginHandler(repo, repo)

	if _, err := login.Execute(t.Context(), Login{Email: "Jane@Example.com.", Password: janePassword}); err != nil {
		t.Errorf("other spelling: error = %v", err)
	}
	if _, err := login.Execute(t.Context(), Login{Email: `"jane"@example.com`, Password: janePassword}); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("invalid email: error = %v, want %v", err, ErrInvalidCredentials)
	}
}
