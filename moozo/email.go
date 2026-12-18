package moozo

import (
	"errors"
	"strings"
	"unicode"

	"golang.org/x/net/idna"
	"golang.org/x/text/unicode/norm"
)

// ErrInvalidEmail is returned for an address NormalizeEmail cannot reduce to
// one canonical spelling.
var ErrInvalidEmail = errors.New("invalid email address")

// NormalizeEmail returns the single spelling of an address that is stored and
// looked up. Without it, one mailbox could hold several accounts: the
// spec's email format accepts quoted local parts ("jane"@example.com), and
// domains have several equivalent forms (example.com., Unicode vs punycode).
//
// The local part is lowercased and NFC-normalized; quoted local parts,
// comments and invisible characters are rejected rather than interpreted. The
// domain is converted to ASCII with IDNA, which also maps lookalike dots and
// fullwidth letters, and loses its trailing dot.
//
// Provider-specific aliases (jane+tag@, Gmail's j.ane@) are left alone: they
// are distinct addresses as far as the standards go.
func NormalizeEmail(s string) (string, error) {
	s = strings.TrimSpace(s)
	at := strings.LastIndexByte(s, '@')
	if at <= 0 || at == len(s)-1 {
		return "", ErrInvalidEmail
	}

	local := norm.NFC.String(strings.ToLower(s[:at]))
	if !validLocalPart(local) {
		return "", ErrInvalidEmail
	}

	domain, err := idna.Lookup.ToASCII(s[at+1:])
	if err != nil {
		return "", ErrInvalidEmail
	}
	domain = strings.TrimSuffix(domain, ".")
	labels := strings.Split(domain, ".")
	if len(labels) < 2 || len(domain) > 253 {
		return "", ErrInvalidEmail
	}
	for _, l := range labels {
		if l == "" || len(l) > 63 {
			return "", ErrInvalidEmail
		}
	}

	addr := local + "@" + domain
	if len(addr) > 254 {
		return "", ErrInvalidEmail
	}
	return addr, nil
}

// validLocalPart accepts an unquoted RFC 5321 dot-string, extended to
// non-ASCII letters (RFC 6531), without control, format or space characters.
func validLocalPart(local string) bool {
	if local == "" || len(local) > 64 ||
		local[0] == '.' || local[len(local)-1] == '.' || strings.Contains(local, "..") {
		return false
	}
	for _, r := range local {
		if r == unicode.ReplacementChar || unicode.In(r, unicode.C, unicode.Z) ||
			strings.ContainsRune(`"(),:;<>@[\] `, r) {
			return false
		}
	}
	return true
}
