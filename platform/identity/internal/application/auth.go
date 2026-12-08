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
	ErrAccessExpired      = domain.ErrAccessExpired
	ErrAccessRotated      = domain.ErrAccessRotated
	ErrRefreshReused      = domain.ErrRefreshReused
	ErrRefreshLimited     = domain.ErrRefreshLimited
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

// DistributedTokens stores only digests and returns deadlines computed by Valkey.
type DistributedTokens interface {
	Authenticate(context.Context, string, [32]byte) (domain.Principal, error)
	Rotate(context.Context, string, [32]byte, [32]byte, [32]byte, time.Duration, time.Duration) (domain.Session, error)
	IdentifyRefresh(context.Context, string, [32]byte) (domain.Principal, error)
	List(context.Context, domain.Principal) ([]domain.SessionInfo, error)
	Account(context.Context, domain.Principal) (domain.Account, error)
}
type DistributedSessionCreator interface {
	CreateDistributed(context.Context, domain.Session) (domain.Session, error)
}

type Service struct {
	store                  Store
	distributed            DistributedTokens
	creator                DistributedSessionCreator
	accessTTL, absoluteTTL time.Duration
	passwords              PasswordVerifier
	tokens                 AccessTokens
	dummyHash              string
	refreshLifetime        time.Duration
	random                 io.Reader
	clock                  func() time.Time
}

type LoginResult struct {
	AccessToken      string
	RefreshToken     string
	RefreshExpiresAt time.Time
	AccessExpiresAt  time.Time
	SessionID        string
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

func NewDistributed(store Store, creator DistributedSessionCreator, cache DistributedTokens, passwords PasswordVerifier, dummy string, access, refresh, absolute time.Duration) (*Service, error) {
	if store == nil || creator == nil || cache == nil || passwords == nil || dummy == "" || access < time.Second || access > refresh || refresh > absolute || absolute > 365*24*time.Hour {
		return nil, errors.New("invalid distributed identity configuration")
	}
	return &Service{store: store, creator: creator, distributed: cache, passwords: passwords, dummyHash: dummy, accessTTL: access, refreshLifetime: refresh, absoluteTTL: absolute, random: rand.Reader, clock: time.Now}, nil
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
	if s.distributed != nil {
		return s.opaquePair(sessionID, func(a, r [32]byte) (domain.Session, error) {
			return s.creator.CreateDistributed(ctx, domain.Session{Account: domain.Account{Login: account.Login, SuperAdmin: account.SuperAdmin, MustChangePassword: account.MustChangePassword}, Principal: domain.Principal{AccountID: account.ID, SessionID: sessionID, AccountVersion: account.Version}, AccessHash: a, RefreshHash: r, ExpiresAt: s.clock().Add(s.absoluteTTL), AccessTTL: s.accessTTL, RefreshTTL: s.refreshLifetime})
		})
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
	return LoginResult{AccessToken: access, RefreshToken: refresh, RefreshExpiresAt: expires, SessionID: sessionID}, nil
}

// Refresh rotates the opaque refresh token without extending its absolute session lifetime.
func (s *Service) Refresh(ctx context.Context, old string) (LoginResult, error) {
	if s.distributed != nil {
		sid, ok := opaqueID(old, "kr1")
		if !ok {
			return LoginResult{}, domain.ErrInvalidSession
		}
		return s.opaquePair(sid, func(a, r [32]byte) (domain.Session, error) {
			return s.distributed.Rotate(ctx, sid, sha256.Sum256([]byte(old)), a, r, s.accessTTL, s.refreshLifetime)
		})
	}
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
	return LoginResult{AccessToken: access, RefreshToken: refresh, RefreshExpiresAt: session.ExpiresAt, SessionID: session.Principal.SessionID}, nil
}

func (s *Service) Authenticate(ctx context.Context, access string) (domain.Principal, error) {
	if s.distributed != nil {
		sid, ok := opaqueID(access, "ka1")
		if !ok {
			return domain.Principal{}, domain.ErrInvalidSession
		}
		return s.distributed.Authenticate(ctx, sid, sha256.Sum256([]byte(access)))
	}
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
	if s.distributed != nil {
		a, err := s.distributed.Account(ctx, p)
		if err != nil {
			return AccountInfo{}, err
		}
		return AccountInfo{ID: a.ID, Login: a.Login, SuperAdmin: a.SuperAdmin, MustChangePassword: a.MustChangePassword}, nil
	}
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

func (s *Service) Distributed() bool { return s.distributed != nil }

func (s *Service) ListSessions(ctx context.Context, p Principal) ([]domain.SessionInfo, error) {
	if s.distributed == nil {
		return nil, domain.ErrInvalidSession
	}
	return s.distributed.List(ctx, p)
}
func (s *Service) RevokeSession(ctx context.Context, p Principal, id string) error {
	if s.distributed == nil || len(id) != 32 {
		return domain.ErrInvalidSession
	}
	if raw, err := base64.RawURLEncoding.Strict().DecodeString(id); err != nil || len(raw) != 24 {
		return domain.ErrInvalidSession
	}
	p.SessionID = id
	return s.store.RevokeSession(ctx, p)
}

// VerifyBrowserSession confirms that the browser cookie still belongs to the
// tab's access credential without rotating or extending the session.
func (s *Service) VerifyBrowserSession(ctx context.Context, access, refresh string) error {
	p, err := s.Authenticate(ctx, access)
	if err != nil {
		return err
	}
	if s.distributed == nil {
		return domain.ErrInvalidSession
	}
	sid, ok := opaqueID(refresh, "kr1")
	if !ok || sid != p.SessionID {
		return domain.ErrInvalidSession
	}
	q, err := s.distributed.IdentifyRefresh(ctx, sid, sha256.Sum256([]byte(refresh)))
	if err != nil {
		return err
	}
	if q.AccountID != p.AccountID || q.AccountVersion != p.AccountVersion {
		return domain.ErrInvalidSession
	}
	return nil
}

func (s *Service) LogoutWithCredential(ctx context.Context, access, refresh string) error {
	if accessID, ok := opaqueID(access, "ka1"); ok {
		if refreshID, ok := opaqueID(refresh, "kr1"); ok && accessID != refreshID {
			return domain.ErrInvalidSession
		}
	}
	p, err := s.Authenticate(ctx, access)
	if err == nil {
		return s.Logout(ctx, p)
	}
	if !errors.Is(err, domain.ErrInvalidSession) && !errors.Is(err, domain.ErrAccessExpired) && !errors.Is(err, domain.ErrAccessRotated) {
		return err
	}
	sid, ok := opaqueID(refresh, "kr1")
	if !ok {
		return nil
	}
	if accessID, _ := opaqueID(access, "ka1"); access != "" && sid != accessID {
		return domain.ErrInvalidSession
	}
	p, err = s.distributed.IdentifyRefresh(ctx, sid, sha256.Sum256([]byte(refresh)))
	if errors.Is(err, domain.ErrInvalidSession) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.Logout(ctx, p)
}

func opaqueID(token, version string) (string, bool) {
	if len(token) != 80 {
		return "", false
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != version || len(parts[1]) != 32 || !validRefreshToken(parts[2]) {
		return "", false
	}
	if id, err := base64.RawURLEncoding.Strict().DecodeString(parts[1]); err != nil || len(id) != 24 {
		return "", false
	}
	return parts[1], true
}
func (s *Service) opaquePair(id string, write func([32]byte, [32]byte) (domain.Session, error)) (LoginResult, error) {
	a, err := randomToken(s.random, 32)
	if err != nil {
		return LoginResult{}, err
	}
	r, err := randomToken(s.random, 32)
	if err != nil {
		return LoginResult{}, err
	}
	access, refresh := "ka1."+id+"."+a, "kr1."+id+"."+r
	stored, err := write(sha256.Sum256([]byte(access)), sha256.Sum256([]byte(refresh)))
	if err != nil {
		return LoginResult{}, err
	}
	return LoginResult{AccessToken: access, RefreshToken: refresh, SessionID: id, AccessExpiresAt: stored.Principal.AccessExpiresAt, RefreshExpiresAt: stored.ExpiresAt}, nil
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
