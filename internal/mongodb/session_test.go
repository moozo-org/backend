package mongodb

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"moozo/moozo"
)

func newSession() *moozo.Session {
	_, hash := moozo.NewSessionToken()
	now := time.Now().UTC().Truncate(time.Millisecond)
	return &moozo.Session{
		TokenHash: hash,
		UserID:    uuid.Must(uuid.NewV7()),
		Role:      moozo.RoleProvider,
		CreatedAt: now,
		ExpiresAt: now.Add(time.Hour),
	}
}

func TestSessions(t *testing.T) {
	cases := map[string]struct {
		// act runs against a repository already holding stored; it returns
		// the session FindSession should then find, or nil for none.
		act func(t *testing.T, repo *Repository, stored *moozo.Session) *moozo.Session
	}{
		"created session is found": {
			act: func(_ *testing.T, _ *Repository, stored *moozo.Session) *moozo.Session { return stored },
		},
		"deleted session is gone": {
			act: func(t *testing.T, repo *Repository, stored *moozo.Session) *moozo.Session {
				if err := repo.DeleteSession(t.Context(), stored.TokenHash); err != nil {
					t.Fatalf("DeleteSession() error = %v", err)
				}
				return nil
			},
		},
		"deleting twice is fine": {
			act: func(t *testing.T, repo *Repository, stored *moozo.Session) *moozo.Session {
				for range 2 {
					if err := repo.DeleteSession(t.Context(), stored.TokenHash); err != nil {
						t.Fatalf("DeleteSession() error = %v", err)
					}
				}
				return nil
			},
		},
		"deleting another session keeps this one": {
			act: func(t *testing.T, repo *Repository, stored *moozo.Session) *moozo.Session {
				if err := repo.DeleteSession(t.Context(), newSession().TokenHash); err != nil {
					t.Fatalf("DeleteSession() error = %v", err)
				}
				return stored
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			repo := newRepository(t)
			stored := newSession()
			if err := repo.CreateSession(t.Context(), stored); err != nil {
				t.Fatalf("CreateSession() error = %v", err)
			}

			want := tc.act(t, repo, stored)

			got, err := repo.FindSession(t.Context(), stored.TokenHash)
			if want == nil {
				if !errors.Is(err, moozo.ErrSessionNotFound) {
					t.Fatalf("FindSession() = %+v, %v; want ErrSessionNotFound", got, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("FindSession() error = %v", err)
			}
			if *got != *want {
				t.Errorf("found %+v, want %+v", *got, *want)
			}
		})
	}
}

func TestDeleteUserSessions(t *testing.T) {
	repo := newRepository(t)
	janes, janesOther, bobs := newSession(), newSession(), newSession()
	janesOther.UserID = janes.UserID
	for _, s := range []*moozo.Session{janes, janesOther, bobs} {
		if err := repo.CreateSession(t.Context(), s); err != nil {
			t.Fatal(err)
		}
	}

	if err := repo.DeleteUserSessions(t.Context(), janes.UserID); err != nil {
		t.Fatalf("DeleteUserSessions() error = %v", err)
	}

	for name, tc := range map[string]struct {
		s    *moozo.Session
		kept bool
	}{
		"user's session":         {s: janes},
		"user's other session":   {s: janesOther},
		"another user's session": {s: bobs, kept: true},
	} {
		_, err := repo.FindSession(t.Context(), tc.s.TokenHash)
		if got := err == nil; got != tc.kept {
			t.Errorf("%s: kept = %t, want %t (err = %v)", name, got, tc.kept, err)
		}
	}
}

func TestDeleteOtherSessions(t *testing.T) {
	repo := newRepository(t)
	keep, other, bobs := newSession(), newSession(), newSession()
	other.UserID = keep.UserID
	for _, s := range []*moozo.Session{keep, other, bobs} {
		if err := repo.CreateSession(t.Context(), s); err != nil {
			t.Fatal(err)
		}
	}

	if err := repo.DeleteOtherSessions(t.Context(), keep.UserID, keep.TokenHash); err != nil {
		t.Fatalf("DeleteOtherSessions() error = %v", err)
	}

	for name, tc := range map[string]struct {
		s    *moozo.Session
		kept bool
	}{
		"kept session":           {s: keep, kept: true},
		"same user's other":      {s: other},
		"another user's session": {s: bobs, kept: true},
	} {
		_, err := repo.FindSession(t.Context(), tc.s.TokenHash)
		if got := err == nil; got != tc.kept {
			t.Errorf("%s: kept = %t, want %t (err = %v)", name, got, tc.kept, err)
		}
	}
}
