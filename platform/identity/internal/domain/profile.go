package domain

import (
	"errors"
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"
)

var ErrInvalidProfile = errors.New("invalid account profile")

type Profile struct{ DisplayName, Email, Phone string }

// NormalizeProfile accepts contact information as unverified data. It does not
// make an email address a login identifier or assert ownership of a mailbox.
func NormalizeProfile(p Profile) (Profile, error) {
	for _, v := range []string{p.DisplayName, p.Email, p.Phone} {
		if !utf8.ValidString(v) || strings.IndexFunc(v, unicode.IsControl) >= 0 {
			return Profile{}, ErrInvalidProfile
		}
	}
	p.DisplayName = strings.TrimSpace(p.DisplayName)
	p.Email = strings.TrimSpace(p.Email)
	p.Phone = strings.TrimSpace(p.Phone)
	if utf8.RuneCountInString(p.DisplayName) > 120 || len(p.Email) > 254 || utf8.RuneCountInString(p.Phone) > 32 {
		return Profile{}, ErrInvalidProfile
	}
	if p.Email != "" {
		a, err := mail.ParseAddress(p.Email)
		if err != nil || a.Address != p.Email || a.Name != "" {
			return Profile{}, ErrInvalidProfile
		}
	}
	for _, r := range p.Phone {
		if !(r >= '0' && r <= '9' || r == '+' || r == '-' || r == '(' || r == ')' || r == ' ') {
			return Profile{}, ErrInvalidProfile
		}
	}
	return p, nil
}
