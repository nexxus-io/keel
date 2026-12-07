// Package domain contains identity concepts independent of transport and storage.
package domain

import (
	"errors"
	"time"
)

var (
	ErrAccountNotFound    = errors.New("account not found")
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrInvalidSession     = errors.New("invalid or expired session")
)

type Account struct {
	ID                 string
	Login              string
	PasswordHash       string
	Enabled            bool
	SuperAdmin         bool
	MustChangePassword bool
	Locked             bool
	Version            int64
}

type Principal struct {
	AccountID      string
	SessionID      string
	AccountVersion int64
	// Set when an access token is verified. Session and refresh operations do
	// not use this field to issue tokens.
	AccessExpiresAt time.Time
}

type Session struct {
	Principal   Principal
	RefreshHash [32]byte
	ExpiresAt   time.Time
}
