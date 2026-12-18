package moozo

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
)

type Role string

const (
	RoleOrganizer Role = "organizer"
	RoleProvider  Role = "provider"
	RoleAdmin     Role = "admin"
)

// Roles lists every role a stored user may hold, in the order the collection
// validator declares them.
var Roles = []Role{RoleOrganizer, RoleProvider, RoleAdmin}

// SelfServiceRoles are the roles anyone can grant themselves by registering.
var SelfServiceRoles = []Role{RoleOrganizer, RoleProvider}

func (r Role) IsSelfService() bool {
	return slices.Contains(SelfServiceRoles, r)
}

// Status tracks whether a user proved they own their email.
type Status string

const (
	// StatusPending is a self-registered user who has not verified their
	// email yet; they cannot log in.
	StatusPending Status = "pending"
	StatusActive  Status = "active"
)

// Statuses lists every status a stored user may have, in the order the
// collection validator declares them.
var Statuses = []Status{StatusPending, StatusActive}

// User is storage-agnostic: persistence formats live with their repository.
type User struct {
	ID           uuid.UUID
	Email        string
	PasswordHash string
	Role         Role
	Status       Status
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

var ErrEmailTaken = errors.New("email already registered")

// ErrUserNotFound is returned when no account matches a lookup.
var ErrUserNotFound = errors.New("user not found")

type UserRepository interface {
	// Register persists a new account.
	Register(ctx context.Context, u *User) error
	// FindUserByEmail matches email case-insensitively and returns
	// ErrUserNotFound when there is no such account.
	FindUserByEmail(ctx context.Context, email string) (*User, error)
	// ActivateUser sets the user's status to active and UpdatedAt to at. It
	// returns ErrUserNotFound when there is no such account.
	ActivateUser(ctx context.Context, id uuid.UUID, at time.Time) error
	// FindUserByID returns ErrUserNotFound when there is no such account.
	FindUserByID(ctx context.Context, id uuid.UUID) (*User, error)
	// UpdatePassword replaces the user's password hash and sets UpdatedAt to
	// at. It returns ErrUserNotFound when there is no such account.
	UpdatePassword(ctx context.Context, id uuid.UUID, passwordHash string, at time.Time) error
}
