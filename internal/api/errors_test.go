package api

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"moozo/internal/api/openapi/generated"
	"moozo/internal/app"
	"moozo/moozo/moozotest"
)

func observed() (*zap.Logger, *observer.ObservedLogs) {
	core, logs := observer.New(zap.DebugLevel)
	return zap.New(core), logs
}

func newTestHandler(production bool) *Handler {
	logger, _ := observed()
	return NewHandler(logger, production, app.New(&moozotest.Repository{}, &moozotest.Repository{}, &moozotest.Repository{}, &moozotest.Repository{}, &moozotest.Mailer{}))
}

func TestErrorHandlerHidesDetailFromClient(t *testing.T) {
	logger, logs := observed()
	rec := httptest.NewRecorder()

	ErrorHandler(logger, true)(t.Context(), rec,
		httptest.NewRequest(http.MethodPost, "/auth/register", nil), io.ErrUnexpectedEOF)

	body, _ := io.ReadAll(rec.Result().Body)
	if strings.Contains(string(body), "unexpected EOF") {
		t.Fatalf("internal error leaked to client: %s", body)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	if logs.FilterMessage("request failed").Len() != 1 {
		t.Fatal("error was not logged")
	}
	if !strings.Contains(logs.All()[0].ContextMap()["error"].(string), "unexpected EOF") {
		t.Fatal("error detail missing from log")
	}
}

func TestErrorBodyDebugOnlyOutsideProduction(t *testing.T) {
	const detail = "mongo: dial tcp 10.0.0.5:27017: refused"
	err := errors.New(detail)

	prod := errorBody(500, err, true)
	if prod.Debug.Set {
		t.Errorf("debug present in production: %q", prod.Debug.Value)
	}
	if prod.ErrorMessage != "Internal Server Error" {
		t.Errorf("ErrorMessage = %q", prod.ErrorMessage)
	}

	dev := errorBody(500, err, false)
	if !dev.Debug.Set || dev.Debug.Value != detail {
		t.Errorf("debug = %+v, want %q", dev.Debug, detail)
	}
}

func TestNewErrorRespectsProduction(t *testing.T) {
	err := errors.New("boom: secret=mongodb://u:p@h/db")

	got := newTestHandler(true).NewError(t.Context(), err)
	if got.StatusCode != 500 {
		t.Errorf("StatusCode = %d, want 500", got.StatusCode)
	}
	payload, _ := got.Response.MarshalJSON()
	if strings.Contains(string(payload), "secret") {
		t.Fatalf("detail leaked in production: %s", payload)
	}

	got = newTestHandler(false).NewError(t.Context(), err)
	payload, _ = got.Response.MarshalJSON()
	if !strings.Contains(string(payload), "secret") {
		t.Fatalf("detail missing outside production: %s", payload)
	}
}

func TestErrorCodeByStatus(t *testing.T) {
	cases := map[int]generated.ErrorCode{
		http.StatusBadRequest:            generated.ErrorCodeInvalidRequest,
		http.StatusUnauthorized:          generated.ErrorCodeUnauthenticated,
		http.StatusForbidden:             generated.ErrorCodeForbidden,
		http.StatusNotFound:              generated.ErrorCodeNotFound,
		http.StatusConflict:              generated.ErrorCodeConflict,
		http.StatusRequestEntityTooLarge: generated.ErrorCodePayloadTooLarge,
		http.StatusUnsupportedMediaType:  generated.ErrorCodeUnsupportedMediaType,
		http.StatusTooManyRequests:       generated.ErrorCodeRateLimited,
		http.StatusNotImplemented:        generated.ErrorCodeNotImplemented,
		http.StatusInternalServerError:   generated.ErrorCodeInternalError,
		http.StatusServiceUnavailable:    generated.ErrorCodeInternalError,
	}
	for status, want := range cases {
		if got := errorCode(status); got != want {
			t.Errorf("errorCode(%d) = %q, want %q", status, got, want)
		}
		// Every generic code must be a value the spec allows.
		if err := want.Validate(); err != nil {
			t.Errorf("%q: %v", want, err)
		}
	}
}

// Clients switch on code, so every error response must carry the right one.
func TestErrorResponsesCarryCode(t *testing.T) {
	srv := newTestServer(t, withUser(t, "jane@example.com", "correct horse"))

	cases := map[string]struct {
		path, body string
		want       generated.ErrorCode
	}{
		"wrong password": {"/auth/login", `{"email":"jane@example.com","password":"wrong horse"}`, generated.ErrorCodeInvalidCredentials},
		"email taken": {"/auth/register",
			`{"last_name":"Doe","first_name":"Jane","terms_accepted":true,"privacy_policy_accepted":true,"email":"jane@example.com","password":"password123","role":"organizer"}`,
			generated.ErrorCodeEmailTaken},
		"invalid body": {"/auth/login", `{"email":"jane"}`, generated.ErrorCodeInvalidRequest},
		"no token":     {"/auth/logout", "", generated.ErrorCodeUnauthenticated},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			rec := serve(t, srv, tc.path, tc.body, "")
			var got generated.Error
			if err := got.UnmarshalJSON(rec.Body.Bytes()); err != nil {
				t.Fatalf("decode %s: %v", rec.Body, err)
			}
			if got.Code != tc.want {
				t.Errorf("code = %q, want %q; body = %s", got.Code, tc.want, rec.Body)
			}
		})
	}
}
