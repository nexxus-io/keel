// Package domain contains identity concepts independent of transport and storage.
package domain

import (
	"errors"
	"time"
)

var (
	ErrAccountNotFound    = errors.New("account not found")
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrAccessExpired      = errors.New("access token expired")
	ErrAccessRotated      = errors.New("access token rotated")
	ErrRefreshReused      = errors.New("refresh token replayed")
	ErrRefreshLimited     = errors.New("refresh temporarily limited")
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
	Account               Account
	Principal             Principal
	RefreshHash           [32]byte
	AccessHash            [32]byte
	AccessTTL, RefreshTTL time.Duration
	ExpiresAt             time.Time
}

type SessionInfo struct {
	ID                string    `json:"id"`
	Current           bool      `json:"current"`
	CreatedAt         time.Time `json:"created_at"`
	LastRefreshAt     time.Time `json:"last_refresh_at"`
	RefreshExpiresAt  time.Time `json:"refresh_expires_at"`
	AbsoluteExpiresAt time.Time `json:"absolute_expires_at"`
}
