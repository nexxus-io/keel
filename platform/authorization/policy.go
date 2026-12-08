package authorization

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/nexxus-io/keel/platform/authorization/internal/domain"
	authpg "github.com/nexxus-io/keel/platform/authorization/internal/infrastructure/postgres"
	"github.com/nexxus-io/keel/platform/identity"
)

func (r *Roles) recoverPolicy(ctx context.Context) error {
	policy := r.identities.PolicyState()
	if policy == nil {
		return nil
	}
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", authpg.RoleLockID); err != nil {
			return err
		}
		return policy.PublishPolicy(ctx)
	})
}

// RecoverPolicy serializes recovery with every runtime policy mutation. A
// recovery publishes a fresh version; old permission entries cannot be reused.
func (m *Module) RecoverPolicy(ctx context.Context) error { return m.roles.recoverPolicy(ctx) }

func (r *Roles) policyHooks() authpg.PolicyHooks {
	policy := r.identities.PolicyState()
	if policy == nil {
		return authpg.PolicyHooks{}
	}
	return authpg.PolicyHooks{Invalidate: policy.BeginPolicy, Publish: r.recoverPolicy}
}

// RequirePermission performs a functional check before entering business
// code. Resource scope and atomic audit continue to be checked in the business
// transaction using the trusted resource target.
func (m *Module) RequirePermission(ctx context.Context, p identity.Principal, code string) error {
	if m == nil || m.state.Load() != 1 {
		return ErrModuleUnavailable
	}
	if m.roles.identities.PolicyState() == nil {
		return nil
	} // original same-DB adapters check inside the transaction
	defs := m.roles.catalogue.Definitions()
	if !slices.ContainsFunc(defs, func(d domain.PermissionDefinition) bool { return string(d.Code) == code }) {
		return ErrForbidden
	}
	grants, err := m.effectivePermissions(ctx, p)
	if err != nil {
		return err
	}
	if !slices.Contains(grants, code) {
		return ErrForbidden
	}
	return nil
}

// EffectivePermissions returns the same functional grants used for HTTP route admission.
func (m *Module) EffectivePermissions(ctx context.Context, p identity.Principal) ([]string, error) {
	if m == nil || m.state.Load() != 1 {
		return nil, ErrModuleUnavailable
	}
	return m.effectivePermissions(ctx, p)
}

func (m *Module) effectivePermissions(ctx context.Context, p identity.Principal) ([]string, error) {
	policy := m.roles.identities.PolicyState()
	if policy == nil {
		return nil, ErrModuleUnavailable
	}
	// CurrentPrincipal was injected by identity middleware; require that the
	// principal came from this runtime and is still backed by a live session.
	account, err := m.roles.identities.Account(ctx, p)
	if err != nil {
		return nil, err
	}
	if account.MustChangePassword {
		return nil, ErrForbidden
	}
	defs := m.roles.catalogue.Definitions()
	data, err := json.Marshal(defs)
	if err != nil {
		return nil, err
	}
	subject := fmt.Sprintf("%s:%d:%x", p.AccountID(), p.AccountVersion(), sha256.Sum256(data))
	if _, grants, err := policy.PolicySnapshot(ctx, subject); err != nil || grants != nil {
		return grants, err
	}
	var grants []string
	bounded, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	err = pgx.BeginFunc(bounded, m.roles.pool, func(tx pgx.Tx) error {
		guard := roleGuard{identities: m.roles.identities, principal: p, catalogue: m.roles.catalogue}
		if err := guard.Prepare(bounded, tx); err != nil {
			return err
		}
		if _, err := tx.Exec(bounded, "SELECT pg_advisory_xact_lock($1)", authpg.RoleLockID); err != nil {
			return err
		}
		version, current, err := policy.PolicySnapshot(bounded, subject)
		if err != nil {
			return err
		}
		if current != nil {
			grants = current
			return nil
		}
		if err := guard.Revalidate(bounded, tx); err != nil {
			return err
		}
		grants = make([]string, 0, len(defs))
		for _, d := range defs {
			allowed := guard.account.SuperAdmin
			if !allowed {
				allowed, err = guard.evaluator.HasPermission(d.Code)
				if err != nil {
					return err
				}
			}
			if allowed {
				grants = append(grants, string(d.Code))
			}
		}
		return policy.SavePolicy(bounded, subject, version, grants, m.roles.identities.PermissionCacheLifetime())
	})
	if err != nil {
		return nil, err
	}
	_, current, err := policy.PolicySnapshot(ctx, subject)
	if err != nil {
		return nil, err
	}
	if current == nil || !slices.Equal(current, grants) {
		return nil, errors.New("authorization changed during cache rebuild")
	}
	if _, err := m.roles.identities.Account(ctx, p); err != nil {
		return nil, err
	}
	return current, nil
}
