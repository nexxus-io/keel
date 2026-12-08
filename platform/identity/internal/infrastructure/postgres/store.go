// Package postgres implements identity persistence with PostgreSQL and pgx.
package postgres

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nexxus-io/keel/foundation/migrate"
	"github.com/nexxus-io/keel/platform/identity/internal/domain"
	"github.com/nexxus-io/keel/platform/identity/internal/infrastructure/sessioncache"
	"github.com/nexxus-io/keel/platform/internal/pglocks"
)

//go:embed 001_identity.sql
var initialMigration string

//go:embed 002_refresh_history.sql
var refreshHistoryMigration string

//go:embed 003_account_profiles.sql
var accountProfilesMigration string

//go:embed 004_session_expiry_index.sql
var sessionExpiryIndexMigration string

//go:embed 005_cache_session_fences.sql
var sessionFenceMigration string

type Store struct {
	pool  *pgxpool.Pool
	cache *sessioncache.Cache
}

func (s *Store) WithCache(cache *sessioncache.Cache) { s.cache = cache }

func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("identity PostgreSQL pool is required")
	}
	return &Store{pool: pool}, nil
}

func (s *Store) Check(ctx context.Context) error {
	if s.cache != nil {
		if err := s.cache.Check(ctx); err != nil {
			return err
		}
	}
	var exists bool
	err := s.pool.QueryRow(ctx, `SELECT to_regclass('identity.accounts') IS NOT NULL AND to_regclass('identity.sessions') IS NOT NULL AND to_regclass('identity.used_refresh_tokens') IS NOT NULL AND to_regclass('identity.schema_migrations') IS NOT NULL`).Scan(&exists)
	if err != nil {
		return err
	}
	if !exists {
		return errors.New("identity database is not migrated")
	}
	runner, err := s.migrations()
	if err != nil {
		return err
	}
	return runner.Check(ctx)
}

// Migrate is an explicitly invoked, checksummed migration, not startup DDL.
func (s *Store) Migrate(ctx context.Context) error {
	runner, err := s.migrations()
	if err != nil {
		return err
	}
	return runner.Apply(ctx)
}

func (s *Store) migrations() (*migrate.Runner, error) {
	// Retain the existing lock ID and migration bytes for compatibility with
	// databases already initialized by earlier development snapshots.
	return migrate.New(s.pool, "identity", pglocks.IdentityMigration, []migrate.Migration{{Version: 1, SQL: initialMigration}, {Version: 2, SQL: refreshHistoryMigration}, {Version: 3, SQL: accountProfilesMigration}, {Version: 4, SQL: sessionExpiryIndexMigration}, {Version: 5, SQL: sessionFenceMigration}})
}

func (s *Store) FindAccount(ctx context.Context, login string) (domain.Account, error) {
	var a domain.Account
	err := s.pool.QueryRow(ctx, `SELECT id::text, login, password_hash, enabled, super_admin, must_change_password, version, COALESCE(locked_until>statement_timestamp(),false) FROM identity.accounts WHERE lower(login)=lower($1)`, login).Scan(&a.ID, &a.Login, &a.PasswordHash, &a.Enabled, &a.SuperAdmin, &a.MustChangePassword, &a.Version, &a.Locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, domain.ErrAccountNotFound
	}
	return a, err
}

func (s *Store) FindAccountByID(ctx context.Context, id string) (domain.Account, error) {
	var a domain.Account
	err := s.pool.QueryRow(ctx, `SELECT id::text, login, password_hash, enabled, super_admin, must_change_password, version, COALESCE(locked_until>statement_timestamp(),false) FROM identity.accounts WHERE id=$1`, id).Scan(&a.ID, &a.Login, &a.PasswordHash, &a.Enabled, &a.SuperAdmin, &a.MustChangePassword, &a.Version, &a.Locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, domain.ErrAccountNotFound
	}
	return a, err
}

func (s *Store) RecordFailedLogin(ctx context.Context, accountID string) error {
	_, err := s.pool.Exec(ctx, `UPDATE identity.accounts SET
		failed_attempts=CASE WHEN locked_until IS NOT NULL AND locked_until<=statement_timestamp() THEN 1 ELSE failed_attempts+1 END,
		locked_until=CASE WHEN (CASE WHEN locked_until IS NOT NULL AND locked_until<=statement_timestamp() THEN 1 ELSE failed_attempts+1 END)>=5 THEN statement_timestamp()+interval '5 minutes' ELSE NULL END
		WHERE id=$1 AND enabled AND (locked_until IS NULL OR locked_until<=statement_timestamp())`, accountID)
	return err
}

func (s *Store) CreateSession(ctx context.Context, session domain.Session) error {
	_, err := s.CreateDistributed(ctx, session)
	return err
}
func (s *Store) CreateDistributed(ctx context.Context, session domain.Session) (domain.Session, error) {
	result := session
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var enabled, locked bool
		var version int64
		err := tx.QueryRow(ctx, `SELECT enabled,version,COALESCE(locked_until>statement_timestamp(),false) FROM identity.accounts WHERE id=$1 FOR UPDATE`, session.Principal.AccountID).Scan(&enabled, &version, &locked)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrInvalidCredentials
		}
		if err != nil {
			return err
		}
		if !enabled || locked || version != session.Principal.AccountVersion {
			return domain.ErrInvalidCredentials
		}
		if _, err := tx.Exec(ctx, `UPDATE identity.accounts SET failed_attempts=0,locked_until=NULL WHERE id=$1`, session.Principal.AccountID); err != nil {
			return err
		}
		var digest []byte
		if s.cache == nil {
			digest = session.RefreshHash[:]
		}
		_, err = tx.Exec(ctx, `INSERT INTO identity.sessions(id,account_id,account_version,refresh_hash,expires_at) VALUES($1,$2,$3,$4,$5)`, session.Principal.SessionID, session.Principal.AccountID, session.Principal.AccountVersion, digest, session.ExpiresAt)
		if err == nil && s.cache != nil {
			result, err = s.cache.Create(ctx, session)
		}
		return err
	})
	return result, err
}

// RotateSession records consumed token hashes. Reuse of any historical token
// revokes the associated session; revocation must commit before returning 401.
func (s *Store) RotateSession(ctx context.Context, previous, next [32]byte, now time.Time) (domain.Session, error) {
	var result domain.Session
	replay := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var sessionID, accountID string
		// This lookup is only a hint; all token/session facts are rechecked after
		// taking locks in the standard account-then-session order.
		err := tx.QueryRow(ctx, `SELECT id,account_id::text FROM identity.sessions WHERE refresh_hash=$1
   UNION ALL SELECT s.id,s.account_id::text FROM identity.used_refresh_tokens h JOIN identity.sessions s ON s.id=h.session_id WHERE h.token_hash=$1 LIMIT 1`, previous[:]).Scan(&sessionID, &accountID)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrInvalidSession
		}
		if err != nil {
			return err
		}
		var enabled bool
		var accountVersion int64
		err = tx.QueryRow(ctx, `SELECT enabled,version FROM identity.accounts WHERE id=$1 FOR UPDATE`, accountID).Scan(&enabled, &accountVersion)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrInvalidSession
		}
		if err != nil {
			return err
		}
		var revoked *time.Time
		var current []byte
		err = tx.QueryRow(ctx, `SELECT account_version,expires_at,revoked_at,refresh_hash FROM identity.sessions WHERE id=$1 AND account_id=$2 FOR UPDATE`, sessionID, accountID).Scan(&result.Principal.AccountVersion, &result.ExpiresAt, &revoked, &current)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrInvalidSession
		}
		if err != nil {
			return err
		}
		var databaseNow time.Time
		if err = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&databaseNow); err != nil {
			return err
		}
		if databaseNow.After(now) {
			now = databaseNow
		}
		if revoked != nil || !enabled || accountVersion != result.Principal.AccountVersion || !result.ExpiresAt.After(now) {
			return domain.ErrInvalidSession
		}
		if !bytes.Equal(current, previous[:]) {
			var used bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM identity.used_refresh_tokens WHERE token_hash=$1 AND session_id=$2)`, previous[:], sessionID).Scan(&used); err != nil {
				return err
			}
			if !used {
				return domain.ErrInvalidSession
			}
			if _, err = tx.Exec(ctx, `UPDATE identity.sessions SET revoked_at=clock_timestamp() WHERE id=$1`, sessionID); err != nil {
				return err
			}
			replay = true
			return nil
		}
		// Reject even a highly unlikely collision with any earlier token digest.
		var duplicate bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM identity.used_refresh_tokens WHERE token_hash=$1)`, next[:]).Scan(&duplicate); err != nil {
			return err
		}
		if duplicate || bytes.Equal(previous[:], next[:]) {
			return errors.New("refresh token collision")
		}
		if _, err = tx.Exec(ctx, `INSERT INTO identity.used_refresh_tokens(token_hash,session_id) VALUES($1,$2)`, previous[:], sessionID); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE identity.sessions SET refresh_hash=$1 WHERE id=$2`, next[:], sessionID); err != nil {
			return err
		}
		result.Principal.AccountID = accountID
		result.Principal.SessionID = sessionID
		return nil
	})
	if err != nil {
		return domain.Session{}, err
	}
	if replay {
		return domain.Session{}, domain.ErrInvalidSession
	}
	return result, nil
}

func (s *Store) SessionActive(ctx context.Context, p domain.Principal, now time.Time) (bool, error) {
	if s.cache != nil {
		return s.cache.Active(ctx, p)
	}
	var active bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM identity.sessions s JOIN identity.accounts a ON a.id=s.account_id WHERE s.id=$1 AND s.account_id=$2 AND s.account_version=$3 AND s.refresh_hash IS NOT NULL AND a.version=$3 AND a.enabled AND s.revoked_at IS NULL AND s.expires_at>$4)`, p.SessionID, p.AccountID, p.AccountVersion, now).Scan(&active)
	return active, err
}

// AccountInTransaction locks account then session until the caller commits.
// The returned facts are authentication state, not an authorization decision.
func AccountInTransaction(ctx context.Context, tx pgx.Tx, p domain.Principal) (domain.Account, error) {
	if tx == nil || p.AccountID == "" || p.SessionID == "" || p.AccountVersion < 0 {
		return domain.Account{}, domain.ErrInvalidSession
	}
	var account domain.Account
	err := tx.QueryRow(ctx, `SELECT id::text,login,enabled,super_admin,must_change_password,version FROM identity.accounts WHERE id=$1 FOR SHARE`, p.AccountID).
		Scan(&account.ID, &account.Login, &account.Enabled, &account.SuperAdmin, &account.MustChangePassword, &account.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Account{}, domain.ErrInvalidSession
	}
	if err != nil {
		return domain.Account{}, err
	}
	if !account.Enabled || account.Version != p.AccountVersion {
		return domain.Account{}, domain.ErrInvalidSession
	}
	var sessionExpiry time.Time
	err = tx.QueryRow(ctx, `SELECT expires_at FROM identity.sessions WHERE id=$1 AND account_id=$2 AND account_version=$3 AND revoked_at IS NULL FOR SHARE`, p.SessionID, p.AccountID, p.AccountVersion).Scan(&sessionExpiry)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Account{}, domain.ErrInvalidSession
	}
	if err != nil {
		return domain.Account{}, err
	}
	// statement_timestamp() was fixed before any row-lock wait. Read the
	// database clock after acquiring both locks to detect expiry while waiting.
	var databaseNow time.Time
	if err := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&databaseNow); err != nil {
		return domain.Account{}, err
	}
	if !sessionExpiry.After(databaseNow) {
		return domain.Account{}, domain.ErrInvalidSession
	}
	return account, nil
}

// AccountPairInTransaction locks both account rows in UUID order before the
// actor's session. Target-account writes must obey the same ordering protocol.
func AccountPairInTransaction(ctx context.Context, tx pgx.Tx, p domain.Principal, targetID string) (domain.Account, domain.Account, error) {
	if tx == nil || p.AccountID == "" || p.SessionID == "" || targetID == "" || p.AccountID == targetID {
		return domain.Account{}, domain.Account{}, domain.ErrInvalidSession
	}
	rows, err := tx.Query(ctx, `SELECT id::text FROM identity.accounts WHERE id IN ($1,$2) ORDER BY id FOR UPDATE`, p.AccountID, targetID)
	if err != nil {
		return domain.Account{}, domain.Account{}, err
	}
	count := 0
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return domain.Account{}, domain.Account{}, err
		}
		count++
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return domain.Account{}, domain.Account{}, err
	}
	rows.Close()
	if count != 2 {
		// Authenticate the actor before reporting a missing target; otherwise a
		// revoked principal could use differing errors to probe account IDs.
		if _, err := AccountInTransaction(ctx, tx, p); err != nil {
			return domain.Account{}, domain.Account{}, err
		}
		return domain.Account{}, domain.Account{}, domain.ErrAccountNotFound
	}
	actor, err := AccountInTransaction(ctx, tx, p)
	if err != nil {
		return domain.Account{}, domain.Account{}, err
	}
	var target domain.Account
	err = tx.QueryRow(ctx, `SELECT id::text,login,enabled,super_admin,must_change_password,version FROM identity.accounts WHERE id=$1`, targetID).
		Scan(&target.ID, &target.Login, &target.Enabled, &target.SuperAdmin, &target.MustChangePassword, &target.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Account{}, domain.Account{}, domain.ErrAccountNotFound
	}
	if err != nil {
		return domain.Account{}, domain.Account{}, err
	}
	return actor, target, nil
}

func (s *Store) RevokeSession(ctx context.Context, p domain.Principal) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE identity.sessions SET revoked_at=COALESCE(revoked_at,now()) WHERE id=$1 AND account_id=$2 AND account_version=$3`, p.SessionID, p.AccountID, p.AccountVersion)
		if err != nil || s.cache == nil {
			return err
		}
		return s.cache.Revoke(ctx, p)
	})
}

func (s *Store) ChangePassword(ctx context.Context, p domain.Principal, oldHash, newHash string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Take the account row exclusively first: AccountInTransaction then
		// rechecks and locks this exact session without a lock-upgrade race.
		var id string
		err := tx.QueryRow(ctx, `SELECT id::text FROM identity.accounts WHERE id=$1 FOR UPDATE`, p.AccountID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrInvalidSession
		}
		if err != nil {
			return err
		}
		if _, err = AccountInTransaction(ctx, tx, p); err != nil {
			return err
		}
		if s.cache != nil {
			active, err := s.cache.Active(ctx, p)
			if err != nil {
				return err
			}
			if !active {
				return domain.ErrInvalidSession
			}
		}
		// Authentication may have expired while waiting for row locks.
		if p.AccessExpiresAt.IsZero() || !p.AccessExpiresAt.After(time.Now()) {
			return domain.ErrInvalidSession
		}
		tag, err := tx.Exec(ctx, `UPDATE identity.accounts SET password_hash=$1,version=version+1,must_change_password=false WHERE id=$2 AND version=$3 AND password_hash=$4 AND enabled`, newHash, p.AccountID, p.AccountVersion, oldHash)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return domain.ErrInvalidSession
		}
		_, err = tx.Exec(ctx, `UPDATE identity.sessions SET revoked_at=COALESCE(revoked_at,now()) WHERE account_id=$1`, p.AccountID)
		if err == nil && s.cache != nil {
			return s.cache.InvalidateAccount(ctx, p.AccountID, p.AccountVersion)
		}
		return err
	})
}

// CreateInitialAccount creates one explicitly supplied account without replacing an existing account.
func (s *Store) CreateInitialAccount(ctx context.Context, id, login, passwordHash string) (bool, error) {
	if id == "" || login == "" || passwordHash == "" {
		return false, errors.New("initial account fields are required")
	}
	created := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, pglocks.IdentityBootstrap); err != nil {
			return err
		}
		// Serialize with ordinary account inserts as well as other bootstraps.
		if _, err := tx.Exec(ctx, `LOCK TABLE identity.accounts IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return err
		}

		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM identity.accounts)`).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return nil
		}
		_, err := tx.Exec(ctx, `INSERT INTO identity.accounts(id,login,password_hash,super_admin,must_change_password) VALUES($1,$2,$3,true,true)`, id, login, passwordHash)
		created = err == nil
		return err
	})
	return created, err
}
