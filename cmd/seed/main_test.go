package main

import (
	"strings"
	"testing"

	"moozo/internal/config"
)

// The seeded accounts, admins included, share a published password, so the
// seed must refuse every shared environment before touching the database.
func TestRunRefusesOutsideLocal(t *testing.T) {
	for _, env := range []config.Env{config.Dev, config.Production} {
		t.Run(string(env), func(t *testing.T) {
			// An unreachable URI: reaching Connect would fail differently.
			err := run(Config{Environment: config.Environment{Env: env}, MongoURI: "mongodb://invalid.invalid:1"})
			if err == nil || !strings.Contains(err.Error(), "refusing to seed") {
				t.Fatalf("run() error = %v, want a refusal", err)
			}
		})
	}
}
