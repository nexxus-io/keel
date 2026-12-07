// Package jwt implements signed access tokens for the identity application.
package jwt

import (
	"errors"
	"time"

	jwtlib "github.com/golang-jwt/jwt/v5"

	"github.com/nexxus-io/keel/platform/identity/internal/domain"
)

type Signer struct {
	key      []byte
	issuer   string
	audience string
	lifetime time.Duration
}
type claims struct {
	SessionID      string `json:"sid"`
	AccountVersion *int64 `json:"av"`
	jwtlib.RegisteredClaims
}

func New(key []byte, issuer, audience string, lifetime time.Duration) (*Signer, error) {
	if len(key) < 32 || issuer == "" || audience == "" || lifetime < time.Minute || lifetime > 30*time.Minute {
		return nil, errors.New("JWT key, issuer, audience or lifetime is invalid")
	}
	return &Signer{key: append([]byte(nil), key...), issuer: issuer, audience: audience, lifetime: lifetime}, nil
}

func (s *Signer) Issue(p domain.Principal, now time.Time) (string, error) {
	if p.AccountID == "" || p.SessionID == "" || p.AccountVersion < 0 {
		return "", errors.New("invalid principal")
	}
	version := p.AccountVersion
	data := claims{SessionID: p.SessionID, AccountVersion: &version, RegisteredClaims: jwtlib.RegisteredClaims{
		Issuer: s.issuer, Subject: p.AccountID, Audience: jwtlib.ClaimStrings{s.audience},
		IssuedAt: jwtlib.NewNumericDate(now), NotBefore: jwtlib.NewNumericDate(now), ExpiresAt: jwtlib.NewNumericDate(now.Add(s.lifetime)),
	}}
	return jwtlib.NewWithClaims(jwtlib.SigningMethodHS256, data).SignedString(s.key)
}

func (s *Signer) Parse(token string, now time.Time) (domain.Principal, error) {
	if len(token) == 0 || len(token) > 4096 {
		return domain.Principal{}, domain.ErrInvalidSession
	}
	data := new(claims)
	parsed, err := jwtlib.ParseWithClaims(token, data, func(t *jwtlib.Token) (any, error) { return s.key, nil },
		jwtlib.WithValidMethods([]string{jwtlib.SigningMethodHS256.Alg()}), jwtlib.WithExpirationRequired(),
		jwtlib.WithIssuedAt(), jwtlib.WithIssuer(s.issuer), jwtlib.WithAudience(s.audience), jwtlib.WithTimeFunc(func() time.Time { return now }))
	if err != nil || !parsed.Valid || data.Subject == "" || data.SessionID == "" || data.AccountVersion == nil || *data.AccountVersion < 0 || data.IssuedAt == nil || data.NotBefore == nil {
		return domain.Principal{}, domain.ErrInvalidSession
	}
	return domain.Principal{AccountID: data.Subject, SessionID: data.SessionID, AccountVersion: *data.AccountVersion, AccessExpiresAt: data.ExpiresAt.Time}, nil
}
