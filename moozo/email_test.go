package moozo

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeEmail(t *testing.T) {
	// Every spelling here reaches jane@example.com's mailbox, so it must not
	// be able to hold a second account.
	for _, in := range []string{
		"jane@example.com",
		"  Jane@Example.COM ",
		"jane@example.com.",
		"jane@example\u3002com", // ideographic full stop
		"jane@ｅｘａｍｐｌｅ.com",      // fullwidth letters
	} {
		got, err := NormalizeEmail(in)
		if err != nil || got != "jane@example.com" {
			t.Errorf("NormalizeEmail(%q) = %q, %v; want jane@example.com", in, got, err)
		}
	}

	cases := map[string]string{
		"jane@exämple.com":        "jane@xn--exmple-cua.com",
		"jane@xn--exmple-cua.com": "jane@xn--exmple-cua.com",
		"jane\u0301@example.com":  "jané@example.com", // decomposed é
		"JANÉ@example.com":        "jané@example.com",
		// Aliases are kept: they are distinct addresses.
		"jane+moozo@example.com": "jane+moozo@example.com",
		"j.ane@gmail.com":        "j.ane@gmail.com",
	}
	for in, want := range cases {
		if got, err := NormalizeEmail(in); err != nil || got != want {
			t.Errorf("NormalizeEmail(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestNormalizeEmailRejects(t *testing.T) {
	for _, in := range []string{
		"",
		"jane",
		"@example.com",
		"jane@",
		`"jane"@example.com`,
		`"a@b"@example.com`,
		"jane(comment)@example.com",
		"jane doe@example.com",
		"jane\u200b@example.com", // zero-width space
		"jane\u00a0@example.com", // no-break space inside
		".jane@example.com",
		"jane.@example.com",
		"ja..ne@example.com",
		"jane@localhost",
		"jane@example..com",
		"jane@exa_mple.com",
		strings.Repeat("a", 65) + "@example.com",
		"jane@" + strings.Repeat("a", 64) + ".com",
	} {
		if got, err := NormalizeEmail(in); !errors.Is(err, ErrInvalidEmail) {
			t.Errorf("NormalizeEmail(%q) = %q, %v; want ErrInvalidEmail", in, got, err)
		}
	}
}
