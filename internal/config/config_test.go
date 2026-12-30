package config

import (
	"os"
	"testing"
)

func TestEnvDecode(t *testing.T) {
	for _, value := range []string{"local", "dev", "production"} {
		var e Env
		if err := e.Decode(value); err != nil {
			t.Errorf("Decode(%q) error = %v", value, err)
		}
		if string(e) != value {
			t.Errorf("Decode(%q) = %q", value, e)
		}
	}

	// Empty, unknown and differently cased values must not pass for an environment.
	for _, value := range []string{"", "staging", "Production", " dev"} {
		e := Local
		if err := e.Decode(value); err == nil {
			t.Errorf("Decode(%q) error = nil, want an error", value)
		}
		if e != Local {
			t.Errorf("Decode(%q) changed the value to %q", value, e)
		}
	}
}

func TestIsProduction(t *testing.T) {
	for env, want := range map[Env]bool{Local: false, Dev: false, Production: true} {
		if got := (Environment{Env: env}).IsProduction(); got != want {
			t.Errorf("IsProduction() for %q = %v, want %v", env, got, want)
		}
	}
}

func TestLoadRequiresAppEnv(t *testing.T) {
	t.Setenv("APP_ENV", "")
	if err := os.Unsetenv("APP_ENV"); err != nil {
		t.Fatal(err)
	}
	if _, err := Load[Environment](); err == nil {
		t.Error("Load() error = nil with APP_ENV unset")
	}

	t.Setenv("APP_ENV", "dev")
	cfg, err := Load[Environment]()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Env != Dev {
		t.Errorf("Env = %q, want dev", cfg.Env)
	}
}
