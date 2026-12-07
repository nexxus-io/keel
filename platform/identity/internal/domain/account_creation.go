package domain

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

var ErrInvalidAccountInput = errors.New("invalid account input")
var ErrLoginTaken = errors.New("login already exists")

// NormalizeLogin follows the login service's trimming and length rules while
// rejecting invisible controls, invalid UTF-8 and PostgreSQL-incompatible NUL.
func NormalizeLogin(login string) (string, error) {
	login = strings.TrimSpace(login)
	if login == "" || len(login) > 254 || !utf8.ValidString(login) {
		return "", ErrInvalidAccountInput
	}
	for _, r := range login {
		if unicode.IsControl(r) {
			return "", ErrInvalidAccountInput
		}
	}
	return login, nil
}
func ValidateInitialPassword(password string) error {
	if len(password) < 10 || len(password) > 72 || !utf8.ValidString(password) {
		return ErrInvalidAccountInput
	}
	return nil
}
