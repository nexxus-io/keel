package domain

import (
	"context"
	"errors"
	"slices"
)

var ErrInvalidTarget = errors.New("invalid authorization target")

// Hierarchy must answer from a consistent, trusted view of active
// organizations. Descendant must be true only for an active descendant with
// an entirely active ancestor path. The caller must coordinate tree changes
// with the transaction in which the decision will be used.
type Hierarchy interface {
	Active(context.Context, string) (bool, error)
	Descendant(context.Context, string, string) (bool, error) // ancestor, descendant
}

// Target identifiers are obtained from trusted resource data, not the caller's
// request. At least one must be present. Global actions need a separate policy.
type Target struct{ OwnerID, OrganizationID string }

// Evaluator is immutable after construction. Roles must be loaded from the
// current account's assignments under the authorization transaction lock.
type Evaluator struct {
	subject, primary string
	roles            []Role
	tree             Hierarchy
}

func NewEvaluator(subject, primary string, roles []Role, tree Hierarchy) (*Evaluator, error) {
	if !uuidPattern.MatchString(subject) || (primary != "" && !uuidPattern.MatchString(primary)) || tree == nil {
		return nil, ErrInvalidTarget
	}
	return &Evaluator{subject: subject, primary: primary, roles: slices.Clone(roles), tree: tree}, nil
}

// Allows pairs an action and its data scope within the same assigned role.
// Another role's broader scope cannot broaden an unrelated action.
func (e *Evaluator) Allows(ctx context.Context, action PermissionCode, target Target) (bool, error) {
	if e == nil || e.tree == nil {
		return false, ErrInvalidTarget
	}
	if _, err := NewPermissionCode(string(action)); err != nil {
		return false, err
	}
	if target.OwnerID == "" && target.OrganizationID == "" {
		return false, ErrInvalidTarget
	}
	if (target.OwnerID != "" && !uuidPattern.MatchString(target.OwnerID)) || (target.OrganizationID != "" && !uuidPattern.MatchString(target.OrganizationID)) {
		return false, ErrInvalidTarget
	}
	if target.OrganizationID != "" {
		active, err := e.tree.Active(ctx, target.OrganizationID)
		if err != nil {
			return false, err
		}
		if !active {
			return false, nil
		}
	}
	for _, role := range e.roles {
		if !role.Enabled() || !slices.Contains(role.Permissions(), action) {
			continue
		}
		scope := role.Scope()
		switch scope.Kind() {
		case ScopeSelf:
			if target.OwnerID != "" && target.OwnerID == e.subject {
				return true, nil
			}
		case ScopeAll:
			return true, nil
		case ScopeOrganization, ScopeSubtree:
			if e.primary == "" || target.OrganizationID == "" {
				continue
			}
			ok, err := e.contains(ctx, e.primary, target.OrganizationID, scope.Kind() == ScopeSubtree)
			if err != nil {
				return false, err
			}
			if ok {
				return true, nil
			}
		case ScopeCustom:
			if target.OrganizationID == "" {
				continue
			}
			for _, root := range scope.Organizations() {
				ok, err := e.contains(ctx, root, target.OrganizationID, scope.IncludesDescendants())
				if err != nil {
					return false, err
				}
				if ok {
					return true, nil
				}
			}
		default:
			return false, ErrInvalidScope
		}
	}
	return false, nil
}

// CanGrant proves the requested role cannot grant more than the actor holds.
// A self/organization/subtree scope depends on an unknown future assignee, so
// only an all-scope grant for that same action can safely cover it. For custom
// scopes, each root must be covered for each action. A delegated subtree is
// covered only by an existing subtree grant, not by enumerating current nodes.
// This is a conservative rule; role assignment requires its own authorization.
func (e *Evaluator) CanGrant(ctx context.Context, actions []PermissionCode, scope Scope) (bool, error) {
	if e == nil || e.tree == nil {
		return false, ErrInvalidTarget
	}
	if _, err := NewScope(scope.Kind(), scope.Organizations(), scope.IncludesDescendants()); err != nil {
		return false, err
	}
	if len(actions) == 0 || len(actions) > 1000 {
		return false, ErrInvalidPermission
	}
	seen := make(map[PermissionCode]struct{}, len(actions))
	for _, action := range actions {
		if _, err := NewPermissionCode(string(action)); err != nil {
			return false, err
		}
		if _, ok := seen[action]; ok {
			return false, ErrDuplicatePermission
		}
		seen[action] = struct{}{}
	}
	for _, id := range scope.Organizations() {
		active, err := e.tree.Active(ctx, id)
		if err != nil {
			return false, err
		}
		if !active {
			return false, nil
		}
	}
	for _, action := range actions {
		if scope.Kind() != ScopeCustom {
			if !e.hasAll(action) {
				return false, nil
			}
			continue
		}
		for _, target := range scope.Organizations() {
			covered := false
			for _, role := range e.roles {
				if !role.Enabled() || !slices.Contains(role.Permissions(), action) {
					continue
				}
				granted := role.Scope()
				if granted.Kind() == ScopeAll {
					covered = true
					break
				}
				var roots []string
				var descendants bool
				switch granted.Kind() {
				case ScopeOrganization, ScopeSubtree:
					if e.primary != "" {
						roots = []string{e.primary}
					}
					descendants = granted.Kind() == ScopeSubtree
				case ScopeCustom:
					roots = granted.Organizations()
					descendants = granted.IncludesDescendants()
				}
				if scope.IncludesDescendants() && !descendants {
					continue
				}
				for _, root := range roots {
					ok, err := e.contains(ctx, root, target, descendants)
					if err != nil {
						return false, err
					}
					if ok {
						covered = true
						break
					}
				}
				if covered {
					break
				}
			}
			if !covered {
				return false, nil
			}
		}
	}
	return true, nil
}

func (e *Evaluator) hasAll(action PermissionCode) bool {
	for _, r := range e.roles {
		if r.Enabled() && r.Scope().Kind() == ScopeAll && slices.Contains(r.Permissions(), action) {
			return true
		}
	}
	return false
}

// HasPermission only determines whether a scoped list may be attempted. It
// does not authorize any particular resource or an unfiltered result.
func (e *Evaluator) HasPermission(action PermissionCode) (bool, error) {
	if e == nil || e.tree == nil {
		return false, ErrInvalidTarget
	}
	if _, err := NewPermissionCode(string(action)); err != nil {
		return false, err
	}
	for _, role := range e.roles {
		if role.Enabled() && slices.Contains(role.Permissions(), action) {
			return true, nil
		}
	}
	return false, nil
}

// AllowsGlobal requires a role that grants the action with an all scope.
// This is intended for global configuration operations with no resource owner.
func (e *Evaluator) AllowsGlobal(action PermissionCode) (bool, error) {
	if e == nil || e.tree == nil {
		return false, ErrInvalidTarget
	}
	if _, err := NewPermissionCode(string(action)); err != nil {
		return false, err
	}
	return e.hasAll(action), nil
}

func (e *Evaluator) contains(ctx context.Context, root, target string, descendants bool) (bool, error) {
	active, err := e.tree.Active(ctx, root)
	if err != nil || !active {
		return false, err
	}
	if root == target {
		return true, nil
	}
	if !descendants {
		return false, nil
	}
	return e.tree.Descendant(ctx, root, target)
}

// CandidateScope is a query prefilter, not a substitute for per-object checks.
// It keeps each action paired with the scope of the role that grants it.
type CandidateScope struct {
	All, Self                    bool
	ExactOrganizations, Subtrees []string
}

func (e *Evaluator) CandidateScope(action PermissionCode) (CandidateScope, error) {
	if e == nil || e.tree == nil {
		return CandidateScope{}, ErrInvalidTarget
	}
	if _, err := NewPermissionCode(string(action)); err != nil {
		return CandidateScope{}, err
	}
	out := CandidateScope{ExactOrganizations: []string{}, Subtrees: []string{}}
	for _, role := range e.roles {
		if !role.Enabled() || !slices.Contains(role.Permissions(), action) {
			continue
		}
		scope := role.Scope()
		switch scope.Kind() {
		case ScopeAll:
			out.All = true
		case ScopeSelf:
			out.Self = true
		case ScopeOrganization:
			if e.primary != "" {
				out.ExactOrganizations = append(out.ExactOrganizations, e.primary)
			}
		case ScopeSubtree:
			if e.primary != "" {
				out.Subtrees = append(out.Subtrees, e.primary)
			}
		case ScopeCustom:
			if scope.IncludesDescendants() {
				out.Subtrees = append(out.Subtrees, scope.Organizations()...)
			} else {
				out.ExactOrganizations = append(out.ExactOrganizations, scope.Organizations()...)
			}
		default:
			return CandidateScope{}, ErrInvalidScope
		}
	}
	slices.Sort(out.ExactOrganizations)
	out.ExactOrganizations = slices.Compact(out.ExactOrganizations)
	slices.Sort(out.Subtrees)
	out.Subtrees = slices.Compact(out.Subtrees)
	return out, nil
}
