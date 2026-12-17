package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ogen-go/ogen/ogenerrors"
	"go.uber.org/zap/zapcore"
	"go.yaml.in/yaml/v3"

	"moozo/internal/api/openapi/generated"
	"moozo/internal/app"
	"moozo/internal/app/query"
	"moozo/moozo"
	"moozo/moozo/moozotest"
)

const authFailed = "authentication failed"

// Security failures skip LoggingMiddleware, so NewError must log them, and
// only client mistakes may become 401s.
func TestNewErrorSecurityFailures(t *testing.T) {
	security := func(err error) error { return &ogenerrors.SecurityError{Security: "BearerAuth", Err: err} }

	cases := map[string]struct {
		err       error
		wantCode  int
		wantLevel zapcore.Level
		wantLog   string // the message NewError logs; none when empty
	}{
		"invalid token": {err: security(query.ErrUnauthenticated), wantCode: http.StatusUnauthorized, wantLevel: zapcore.WarnLevel, wantLog: authFailed},
		"no token": {
			err:      &ogenerrors.SecurityError{Err: ogenerrors.ErrSecurityRequirementIsNotSatisfied},
			wantCode: http.StatusUnauthorized, wantLevel: zapcore.WarnLevel, wantLog: authFailed,
		},
		"wrong role":      {err: security(ErrForbidden), wantCode: http.StatusForbidden, wantLevel: zapcore.WarnLevel, wantLog: "access denied"},
		"database outage": {err: security(errors.New("boom")), wantCode: http.StatusInternalServerError, wantLevel: zapcore.ErrorLevel, wantLog: authFailed},
		// LoggingMiddleware already logged it.
		"handler error": {err: errors.New("boom"), wantCode: http.StatusInternalServerError},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			logger, logs := observed()
			h := NewHandler(logger, true, app.New(&moozotest.Repository{}, &moozotest.Repository{}, &moozotest.Repository{}, &moozotest.Repository{}, &moozotest.Repository{}, &moozotest.Mailer{}))

			got := h.NewError(t.Context(), tc.err)
			if got.StatusCode != tc.wantCode {
				t.Errorf("status = %d, want %d", got.StatusCode, tc.wantCode)
			}

			if tc.wantLog == "" {
				if n := logs.Len(); n != 0 {
					t.Errorf("logged %d entries, want none", n)
				}
				return
			}
			entries := logs.All()
			if len(entries) != 1 || entries[0].Message != tc.wantLog || entries[0].Level != tc.wantLevel {
				t.Errorf("entries = %+v, want one at %s", entries, tc.wantLevel)
			}
		})
	}
}

// Guest sessions are not implemented yet: a guest token must be refused, not
// reach the route (which would answer 501 today, and real data later).
func TestGuestTokenRejected(t *testing.T) {
	srv := newTestServer(t, &moozotest.Repository{})

	req := httptest.NewRequest(http.MethodGet, "/events/"+uuid.NewString()+"/room", nil)
	req.Header.Set("X-Guest-Token", "any-token")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401; body = %s", rec.Code, rec.Body)
	}
}

func TestHandleBearerAuthChecksRoles(t *testing.T) {
	cases := map[string]struct {
		role    moozo.Role
		allowed []string // the operation's roles in the spec
		wantErr error
	}{
		"no roles listed":    {role: moozo.RoleProvider},
		"role listed":        {role: moozo.RoleOrganizer, allowed: []string{"organizer"}},
		"one of several":     {role: moozo.RoleAdmin, allowed: []string{"organizer", "admin"}},
		"role not listed":    {role: moozo.RoleProvider, allowed: []string{"organizer"}, wantErr: ErrForbidden},
		"admin not implicit": {role: moozo.RoleAdmin, allowed: []string{"provider"}, wantErr: ErrForbidden},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			repo := &moozotest.Repository{}
			token, hash := moozo.NewSessionToken()
			err := repo.CreateSession(t.Context(), &moozo.Session{
				TokenHash: hash, UserID: uuid.Must(uuid.NewV7()), Role: tc.role, ExpiresAt: time.Now().Add(time.Hour),
			})
			if err != nil {
				t.Fatal(err)
			}
			logger, _ := observed()
			h := NewHandler(logger, false, app.New(repo, repo, repo, repo, repo, &moozotest.Mailer{}))

			ctx, err := h.HandleBearerAuth(t.Context(), "", generated.BearerAuth{Token: token, Roles: tc.allowed})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if _, ok := sessionFrom(ctx); ok != (tc.wantErr == nil) {
				t.Errorf("session in context = %t, want %t", ok, tc.wantErr == nil)
			}
		})
	}
}

// A role misspelled in the spec would lock everyone out of the operation.
func TestSpecSecurityRolesAreDomainRoles(t *testing.T) {
	// A path item also holds parameters, so only its methods are decoded.
	var spec struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err := yaml.Unmarshal(specFile, &spec); err != nil {
		t.Fatal(err)
	}

	for path, item := range spec.Paths {
		for method, node := range item {
			if !slices.Contains([]string{"get", "put", "post", "patch", "delete"}, method) {
				continue
			}
			var op struct {
				Security []map[string][]string `yaml:"security"`
			}
			if err := node.Decode(&op); err != nil {
				t.Fatal(err)
			}
			for _, requirement := range op.Security {
				for scheme, roles := range requirement {
					for _, r := range roles {
						if !slices.Contains(moozo.Roles, moozo.Role(r)) {
							t.Errorf("%s %s: %s role %q is not in moozo.Roles", method, path, scheme, r)
						}
					}
				}
			}
		}
	}
}

// The spec's "Requires role" routes carry bearerAuth scopes, so the role guard
// stops other roles before the handler, even while it is a 501 stub.
func TestSpecRolesAreEnforced(t *testing.T) {
	cases := map[string]struct {
		role moozo.Role
		want int
	}{
		"organizer reaches the handler": {role: moozo.RoleOrganizer, want: http.StatusNotImplemented},
		"provider is refused":           {role: moozo.RoleProvider, want: http.StatusForbidden},
		"admin is not implicit":         {role: moozo.RoleAdmin, want: http.StatusForbidden},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			repo := &moozotest.Repository{}
			token, hash := moozo.NewSessionToken()
			err := repo.CreateSession(t.Context(), &moozo.Session{
				TokenHash: hash, UserID: uuid.Must(uuid.NewV7()), Role: tc.role, ExpiresAt: time.Now().Add(time.Hour),
			})
			if err != nil {
				t.Fatal(err)
			}

			req := httptest.NewRequest(http.MethodGet, "/events", nil)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			newTestServer(t, repo).ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Errorf("GET /events as %s: status = %d, want %d", tc.role, rec.Code, tc.want)
			}
		})
	}
}
