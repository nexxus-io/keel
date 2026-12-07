// Package application orchestrates identity use cases through explicit ports.
package application

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/nexxus-io/keel/platform/identity/internal/domain"
)

var (
	ErrInvalidCredentials = domain.ErrInvalidCredentials
	ErrInvalidSession     = domain.ErrInvalidSession
	ErrAccountNotFound    = domain.ErrAccountNotFound
)

type Principal = domain.Principal

// Store implementations must check account status and version atomically when
// creating, rotating, or verifying a session. Rotate must allow only one winner.
type Store interface {
	FindAccount(context.Context, string) (domain.Account, error)
	FindAccountByID(context.Context, string) (domain.Account, error)
	RecordFailedLogin(context.Context, string) error
	CreateSession(context.Context, domain.Session) error
	RotateSession(context.Context, [32]byte, [32]byte, time.Time) (domain.Session, error)
	SessionActive(context.Context, domain.Principal, time.Time) (bool, error)
	RevokeSession(context.Context, domain.Principal) error
	ChangePassword(context.Context, domain.Principal, string, string) error
}

type PasswordVerifier interface {
	Verify(hash, password string) bool
	Hash(password string) (string, error)
}
type AccessTokens interface {
	Issue(domain.Principal, time.Time) (string, error)
	Parse(string, time.Time) (domain.Principal, error)
}

type Service struct {
	store           Store
	passwords       PasswordVerifier
	tokens          AccessTokens
	dummyHash       string
	refreshLifetime time.Duration
	random          io.Reader
	clock           func() time.Time
}

type LoginResult struct {
	AccessToken      string
	RefreshToken     string
	RefreshExpiresAt time.Time
}

type AccountInfo struct {
	ID                 string
	Login              string
	SuperAdmin         bool
	MustChangePassword bool
}

func New(store Store, passwords PasswordVerifier, tokens AccessTokens, dummyHash string, refreshLifetime time.Duration) (*Service, error) {
	if store == nil || passwords == nil || tokens == nil || dummyHash == "" || refreshLifetime <= 0 {
		return nil, errors.New("identity service dependencies and refresh lifetime are required")
	}
	return &Service{store: store, passwords: passwords, tokens: tokens, dummyHash: dummyHash, refreshLifetime: refreshLifetime, random: rand.Reader, clock: time.Now}, nil
}

func (s *Service) Login(ctx context.Context, login, password string) (LoginResult, error) {
	login = strings.TrimSpace(login)
	if login == "" || len(login) > 254 || password == "" || len(password) > 72 {
		return LoginResult{}, domain.ErrInvalidCredentials
	}
	account, err := s.store.FindAccount(ctx, login)
	if errors.Is(err, domain.ErrAccountNotFound) {
		s.passwords.Verify(s.dummyHash, password)
		return LoginResult{}, domain.ErrInvalidCredentials
	}
	if err != nil {
		return LoginResult{}, err
	}
	validPassword := s.passwords.Verify(account.PasswordHash, password)
	if !validPassword && account.Enabled && !account.Locked {
		if err := s.store.RecordFailedLogin(ctx, account.ID); err != nil {
			return LoginResult{}, err
		}
	}
	if !validPassword || !account.Enabled || account.Locked {
		return LoginResult{}, domain.ErrInvalidCredentials
	}
	sessionID, err := randomToken(s.random, 24)
	if err != nil {
		return LoginResult{}, err
	}
	refresh, err := randomToken(s.random, 32)
	if err != nil {
		return LoginResult{}, err
	}
	now := s.clock().UTC()
	principal := domain.Principal{AccountID: account.ID, SessionID: sessionID, AccountVersion: account.Version}
	access, err := s.tokens.Issue(principal, now)
	if err != nil {
		return LoginResult{}, err
	}
	expires := now.Add(s.refreshLifetime)
	if err := s.store.CreateSession(ctx, domain.Session{Principal: principal, RefreshHash: sha256.Sum256([]byte(refresh)), ExpiresAt: expires}); err != nil {
		return LoginResult{}, err
	}
	return LoginResult{AccessToken: access, RefreshToken: refresh, RefreshExpiresAt: expires}, nil
}

// Refresh rotates the opaque refresh token without extending its absolute session lifetime.
func (s *Service) Refresh(ctx context.Context, old string) (LoginResult, error) {
	if !validRefreshToken(old) {
		return LoginResult{}, domain.ErrInvalidSession
	}
	refresh, err := randomToken(s.random, 32)
	if err != nil {
		return LoginResult{}, err
	}
	now := s.clock().UTC()
	session, err := s.store.RotateSession(ctx, sha256.Sum256([]byte(old)), sha256.Sum256([]byte(refresh)), now)
	if err != nil {
		return LoginResult{}, err
	}
	access, err := s.tokens.Issue(session.Principal, now)
	if err != nil {
		return LoginResult{}, fmt.Errorf("issue access token after rotation: %w", err)
	}
	return LoginResult{AccessToken: access, RefreshToken: refresh, RefreshExpiresAt: session.ExpiresAt}, nil
}

func (s *Service) Authenticate(ctx context.Context, access string) (domain.Principal, error) {
	now := s.clock().UTC()
	principal, err := s.tokens.Parse(access, now)
	if err != nil {
		return domain.Principal{}, domain.ErrInvalidSession
	}
	active, err := s.store.SessionActive(ctx, principal, now)
	if err != nil {
		return domain.Principal{}, err
	}
	if !active {
		return domain.Principal{}, domain.ErrInvalidSession
	}
	return principal, nil
}

func (s *Service) Logout(ctx context.Context, principal domain.Principal) error {
	return s.store.RevokeSession(ctx, principal)
}

func (s *Service) AccountInfo(ctx context.Context, p domain.Principal) (AccountInfo, error) {
	active, err := s.store.SessionActive(ctx, p, s.clock().UTC())
	if err != nil {
		return AccountInfo{}, err
	}
	if !active {
		return AccountInfo{}, domain.ErrInvalidSession
	}
	a, err := s.store.FindAccountByID(ctx, p.AccountID)
	if errors.Is(err, domain.ErrAccountNotFound) {
		return AccountInfo{}, domain.ErrInvalidSession
	}
	if err != nil {
		return AccountInfo{}, err
	}
	if !a.Enabled || a.Version != p.AccountVersion {
		return AccountInfo{}, domain.ErrInvalidSession
	}
	return AccountInfo{ID: a.ID, Login: a.Login, SuperAdmin: a.SuperAdmin, MustChangePassword: a.MustChangePassword}, nil
}

// ChangePassword revokes all existing sessions atomically with the password change.
func (s *Service) ChangePassword(ctx context.Context, principal domain.Principal, current, next string) error {
	if len(current) == 0 || len(current) > 72 || len(next) < 10 || len(next) > 72 || current == next {
		return domain.ErrInvalidCredentials
	}
	account, err := s.store.FindAccountByID(ctx, principal.AccountID)
	if errors.Is(err, domain.ErrAccountNotFound) {
		return domain.ErrInvalidSession
	}
	if err != nil {
		return err
	}
	if !account.Enabled || account.Version != principal.AccountVersion {
		return domain.ErrInvalidSession
	}
	if !s.passwords.Verify(account.PasswordHash, current) {
		return domain.ErrInvalidCredentials
	}
	hash, err := s.passwords.Hash(next)
	if err != nil {
		return err
	}
	return s.store.ChangePassword(ctx, principal, account.PasswordHash, hash)
}

func randomToken(reader io.Reader, size int) (string, error) {
	b := make([]byte, size)
	if _, err := io.ReadFull(reader, b); err != nil {
		return "", errors.New("secure token generation failed")
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func validRefreshToken(token string) bool {
	if len(token) != base64.RawURLEncoding.EncodedLen(32) {
		return false
	}
	b, err := base64.RawURLEncoding.DecodeString(token)
	return err == nil && len(b) == 32
}
