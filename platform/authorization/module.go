package authorization

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nexxus-io/keel/foundation/module"
	"github.com/nexxus-io/keel/platform/audit"
	"github.com/nexxus-io/keel/platform/identity"
	"github.com/nexxus-io/keel/platform/organization"
)

var ErrModuleUnavailable = errors.New("authorization module is not running")

// Service is the capability explicitly injected into a consuming module.
// It is unavailable until the provider has started and after it has stopped.
type Service interface {
	Create(context.Context, identity.Principal, RoleInput) (Role, error)
	Revise(context.Context, identity.Principal, string, int64, RoleInput) (Role, error)
	SetEnabled(context.Context, identity.Principal, string, int64, bool) (Role, error)
	Delete(context.Context, identity.Principal, string, int64) error
	List(context.Context, identity.Principal, RoleQuery) (RolePage, error)
	GetAssignments(context.Context, identity.Principal, string) (AssignmentSet, error)
	ReplaceAssignments(context.Context, identity.Principal, string, int64, []string) (AssignmentSet, error)
}

// Module is single-use and exposes no HTTP routes. The composition root must
// inject the same identity instance into the host and this module.
type Module struct {
	roles        *Roles
	state        atomic.Uint32
	stopRecovery context.CancelFunc
	recoveryDone chan struct{}
}

func NewModule(pool *pgxpool.Pool, identities *identity.Runtime, definitions []PermissionDefinition) (*Module, error) {
	roles, err := NewRoles(pool, identities, definitions)
	if err != nil {
		return nil, err
	}
	return &Module{roles: roles}, nil
}

func (*Module) Name() string       { return "authorization" }
func (*Module) HTTPPrefix() string { return "" }
func (*Module) Requires() []string { return []string{"identity"} }
func (m *Module) DependencyBindings() []module.Module {
	return []module.Module{m.roles.identities.Module()}
}
func (*Module) RegisterRoutes(module.Router) error { return nil }

// UsesIdentity supports fail-fast validation of explicitly wired adapters.
func (m *Module) UsesIdentity(identities *identity.Runtime) bool {
	return m != nil && m.roles != nil && identities != nil && m.roles.identities == identities
}

// Start checks versions and critical table presence but does not run migrations.
func (m *Module) Start(ctx context.Context) error {
	if m == nil || m.roles == nil || !m.state.CompareAndSwap(0, 3) {
		return errors.New("authorization module cannot start")
	}
	if err := m.check(ctx); err != nil {
		m.state.Store(2)
		return err
	}
	if err := m.RecoverPolicy(ctx); err != nil {
		m.state.Store(2)
		return err
	}
	if err := ctx.Err(); err != nil {
		m.state.Store(2)
		return err
	}
	if !m.state.CompareAndSwap(3, 1) {
		return ErrModuleUnavailable
	}
	if policy := m.roles.identities.PolicyState(); policy != nil {
		loop, cancel := context.WithCancel(context.Background())
		m.stopRecovery = cancel
		m.recoveryDone = make(chan struct{})
		go m.recoverUntilStopped(loop, policy)
	}
	return nil
}
func (m *Module) recoverUntilStopped(ctx context.Context, policy identity.PolicyState) {
	defer close(m.recoveryDone)
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			recovery, cancel := context.WithTimeout(ctx, 4*time.Second)
			needed, err := policy.NeedsPolicyRecovery(recovery)
			if err == nil && needed {
				if err = m.RecoverPolicy(recovery); err != nil && ctx.Err() == nil {
					slog.Warn("authorization recovery unavailable")
				} else if err == nil {
					slog.Info("authorization policy recovered")
				}
			}
			cancel()
		}
	}
}
func (m *Module) Stop(ctx context.Context) error {
	if m != nil {
		m.state.Store(2)
		if m.stopRecovery != nil {
			m.stopRecovery()
			select {
			case <-m.recoveryDone:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	return nil
}
func (m *Module) Ready(ctx context.Context) error {
	if m == nil || m.state.Load() != 1 {
		return ErrModuleUnavailable
	}
	if err := m.check(ctx); err != nil {
		return err
	}
	if m.state.Load() != 1 {
		return ErrModuleUnavailable
	}
	return nil
}
func (m *Module) check(ctx context.Context) error {
	for _, step := range []struct {
		name  string
		check func(context.Context, *pgxpool.Pool) error
	}{
		{"identity", identity.CheckIdentity}, {"organization", organization.Check}, {"authorization", Check}, {"audit", audit.Check},
	} {
		if err := step.check(ctx, m.roles.pool); err != nil {
			return fmt.Errorf("%s readiness: %w", step.name, err)
		}
	}
	return nil
}

func (m *Module) Service() Service { return &moduleService{owner: m} }

type moduleService struct{ owner *Module }

func (s *moduleService) roles(ctx context.Context) (*Roles, error) {
	if s == nil || s.owner == nil {
		return nil, ErrModuleUnavailable
	}
	if err := s.owner.Ready(ctx); err != nil {
		return nil, fmt.Errorf("authorization module unready: %w", err)
	}
	return s.owner.roles, nil
}
func (s *moduleService) Create(ctx context.Context, p identity.Principal, in RoleInput) (Role, error) {
	r, err := s.roles(ctx)
	if err != nil {
		return Role{}, err
	}
	return r.Create(ctx, p, in)
}
func (s *moduleService) Revise(ctx context.Context, p identity.Principal, id string, v int64, in RoleInput) (Role, error) {
	r, err := s.roles(ctx)
	if err != nil {
		return Role{}, err
	}
	return r.Revise(ctx, p, id, v, in)
}
func (s *moduleService) SetEnabled(ctx context.Context, p identity.Principal, id string, v int64, enabled bool) (Role, error) {
	r, err := s.roles(ctx)
	if err != nil {
		return Role{}, err
	}
	return r.SetEnabled(ctx, p, id, v, enabled)
}
func (s *moduleService) Delete(ctx context.Context, p identity.Principal, id string, v int64) error {
	r, err := s.roles(ctx)
	if err != nil {
		return err
	}
	return r.Delete(ctx, p, id, v)
}
func (s *moduleService) List(ctx context.Context, p identity.Principal, q RoleQuery) (RolePage, error) {
	r, err := s.roles(ctx)
	if err != nil {
		return RolePage{}, err
	}
	return r.List(ctx, p, q)
}
func (s *moduleService) GetAssignments(ctx context.Context, p identity.Principal, id string) (AssignmentSet, error) {
	r, err := s.roles(ctx)
	if err != nil {
		return AssignmentSet{}, err
	}
	return r.GetAssignments(ctx, p, id)
}
func (s *moduleService) ReplaceAssignments(ctx context.Context, p identity.Principal, id string, v int64, ids []string) (AssignmentSet, error) {
	r, err := s.roles(ctx)
	if err != nil {
		return AssignmentSet{}, err
	}
	return r.ReplaceAssignments(ctx, p, id, v, ids)
}
