package config

import (
	"fmt"

	"github.com/kelseyhightower/envconfig"
)

// Env is where the program runs. Every environment-dependent behavior derives
// from it instead of having its own flag, so behaviors cannot be combined
// wrongly.
type Env string

const (
	// Local is a developer machine, compose or CI: emails may be logged
	// instead of sent, and the seed command may run.
	Local Env = "local"
	// Dev is a shared, internet-facing development environment: docs and
	// error details stay on, but emails must really be sent.
	Dev Env = "dev"
	// Production hides docs and error details and requires real emails.
	Production Env = "production"
)

// Decode implements envconfig.Decoder, so an unknown or empty APP_ENV fails
// at load instead of silently picking a behavior.
func (e *Env) Decode(value string) error {
	switch v := Env(value); v {
	case Local, Dev, Production:
		*e = v
		return nil
	default:
		return fmt.Errorf("must be %s, %s or %s, got %q", Local, Dev, Production, value)
	}
}

// Environment is embedded, not named, in each command's config, so its key
// stays unprefixed (a named field would also accept ENVIRONMENT_APP_ENV).
type Environment struct {
	// No default: a forgotten APP_ENV must stop the program, not fall back
	// to the most permissive environment.
	Env Env `envconfig:"APP_ENV" required:"true"`
}

// IsProduction reports whether docs and error details must be hidden.
func (e Environment) IsProduction() bool { return e.Env == Production }

func Load[T any]() (T, error) {
	var c T
	err := envconfig.Process("", &c)
	return c, err
}
