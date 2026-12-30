package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"go.uber.org/zap"

	"moozo/internal/api"
	"moozo/internal/app"
	"moozo/internal/config"
	"moozo/internal/mail"

	"github.com/stretchr/testify/require"
)

// t.Setenv registers the restore; os.Unsetenv does the actual clearing.
func clearEnv(t *testing.T) {
	for _, k := range []string{"PORT", "APP_ENV", "ENVIRONMENT_APP_ENV", "MONGODB_URI", "MONGODB_DATABASE",
		"BREVO_API_KEY", "MAIL_FROM_EMAIL", "MAIL_FROM_NAME"} {
		t.Setenv(k, "")
		err := os.Unsetenv(k)
		require.NoError(t, err)
	}
}

func TestConfigDefaults(t *testing.T) {
	clearEnv(t)
	t.Setenv("APP_ENV", "local")

	cfg, err := config.Load[Config]()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Port != 8080 {
		t.Errorf("Port = %d, want 8080", cfg.Port)
	}
	if cfg.MongoURI != "mongodb://localhost:27017" {
		t.Errorf("MongoURI = %q", cfg.MongoURI)
	}
	if cfg.MongoDatabase != "moozo" {
		t.Errorf("MongoDatabase = %q", cfg.MongoDatabase)
	}
}

func TestConfigReadsUppercaseNames(t *testing.T) {
	clearEnv(t)
	t.Setenv("PORT", "9090")
	t.Setenv("APP_ENV", "production")
	t.Setenv("MONGODB_URI", "mongodb://mongo:27017")

	cfg, err := config.Load[Config]()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Port != 9090 {
		t.Errorf("Port = %d, want 9090", cfg.Port)
	}
	if !cfg.IsProduction() {
		t.Errorf("Env = %q, want production", cfg.Env)
	}
	if cfg.MongoURI != "mongodb://mongo:27017" {
		t.Errorf("MongoURI = %q", cfg.MongoURI)
	}
}

// A forgotten APP_ENV must stop the server rather than default to the most
// permissive environment, and a typo must not pass for one.
func TestAppEnvIsRequiredAndValidated(t *testing.T) {
	for name, value := range map[string]*string{
		"unset":   nil,
		"empty":   new(string),
		"unknown": ptr("staging"),
		"case":    ptr("Production"),
	} {
		t.Run(name, func(t *testing.T) {
			clearEnv(t)
			if value != nil {
				t.Setenv("APP_ENV", *value)
			}
			if _, err := config.Load[Config](); err == nil {
				t.Error("Load() error = nil, want an APP_ENV error")
			}
		})
	}

	for _, env := range []config.Env{config.Local, config.Dev, config.Production} {
		t.Run(string(env), func(t *testing.T) {
			clearEnv(t)
			t.Setenv("APP_ENV", string(env))
			cfg, err := config.Load[Config]()
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if cfg.Env != env {
				t.Errorf("Env = %q, want %q", cfg.Env, env)
			}
			if cfg.IsProduction() != (env == config.Production) {
				t.Errorf("IsProduction() = %v for %q", cfg.IsProduction(), env)
			}
		})
	}
}

// Environment is embedded so that only APP_ENV is read; a named field would
// also accept ENVIRONMENT_APP_ENV.
func TestAppEnvIsThePrimaryKey(t *testing.T) {
	clearEnv(t)
	t.Setenv("ENVIRONMENT_APP_ENV", "production")
	t.Setenv("APP_ENV", "local")

	cfg, err := config.Load[Config]()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Env != config.Local {
		t.Errorf("Env = %q, want local: ENVIRONMENT_APP_ENV must be ignored", cfg.Env)
	}
}

func ptr[T any](v T) *T { return &v }

func TestNewMailer(t *testing.T) {
	cases := map[string]struct {
		cfg     Config
		want    string // the mailer's type
		wantErr bool
	}{
		"local without key": {cfg: env(config.Local), want: "mail.Log"},
		"dev without key":   {cfg: env(config.Dev), wantErr: true},
		"production without key": {
			cfg:     env(config.Production),
			wantErr: true,
		},
		"brevo": {
			cfg:  Config{Environment: config.Environment{Env: config.Dev}, BrevoAPIKey: "key", MailFromEmail: "noreply@moozo.test"},
			want: fmt.Sprintf("%T", &mail.Brevo{}),
		},
		"brevo without sender": {cfg: Config{Environment: config.Environment{Env: config.Local}, BrevoAPIKey: "key"}, wantErr: true},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := newMailer(tc.cfg, zap.NewNop())
			if (err != nil) != tc.wantErr {
				t.Fatalf("newMailer() error = %v, wantErr %v", err, tc.wantErr)
			}
			if !tc.wantErr && fmt.Sprintf("%T", got) != tc.want {
				t.Errorf("newMailer() = %T, want %s", got, tc.want)
			}
		})
	}
}

func env(e config.Env) Config {
	return Config{Environment: config.Environment{Env: e}}
}

// The docs follow APP_ENV: served in local and dev, absent in production,
// where the request falls through to the API server instead.
func TestNewHTTPServerDocs(t *testing.T) {
	apiServer := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	})

	for e, wantDocs := range map[config.Env]bool{config.Local: true, config.Dev: true, config.Production: false} {
		t.Run(string(e), func(t *testing.T) {
			cfg := env(e)
			cfg.Port = 9090
			handler := api.NewHandler(zap.NewNop(), cfg.IsProduction(), app.Application{})
			srv := newHTTPServer(cfg, zap.NewNop(), handler, apiServer)

			if srv.Addr != ":9090" {
				t.Errorf("Addr = %q, want :9090", srv.Addr)
			}
			for _, path := range []string{"/docs", "/docs/openapi.yaml"} {
				rec := httptest.NewRecorder()
				srv.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
				if served := rec.Code == http.StatusOK; served != wantDocs {
					t.Errorf("GET %s = %d, want docs served: %v", path, rec.Code, wantDocs)
				}
			}

			rec := httptest.NewRecorder()
			srv.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/auth/login", nil))
			if rec.Code != http.StatusTeapot {
				t.Errorf("GET /auth/login = %d, want it routed to the API server", rec.Code)
			}
		})
	}
}
