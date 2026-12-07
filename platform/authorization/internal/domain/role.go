// Package domain owns authorization invariants independent of storage or transport.
package domain

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

var (
	ErrInvalidPermission = errors.New("invalid permission code")
	ErrInvalidScope      = errors.New("invalid data scope")
	ErrInvalidRole       = errors.New("invalid role")
	ErrVersionConflict   = errors.New("role version conflict")
	ErrProtectedRole     = errors.New("built-in role is protected")
	ErrRoleAssigned      = errors.New("role is still assigned")
	ErrRoleNotFound      = errors.New("role not found")
	ErrRoleNameTaken     = errors.New("role name already exists")
)

var permissionPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*(\.[a-z][a-z0-9_-]*)+$`)
var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func ValidRoleID(id string) bool { return uuidPattern.MatchString(id) }

// PermissionCode is a stable machine identifier. Display names must be kept separately.
type PermissionCode string

func NewPermissionCode(value string) (PermissionCode, error) {
	if len(value) > 128 || !permissionPattern.MatchString(value) {
		return "", ErrInvalidPermission
	}
	return PermissionCode(value), nil
}

type ScopeKind string

const (
	ScopeSelf         ScopeKind = "self"
	ScopeOrganization ScopeKind = "organization"
	ScopeSubtree      ScopeKind = "subtree"
	ScopeCustom       ScopeKind = "custom"
	ScopeAll          ScopeKind = "all"
)

// Scope deliberately holds organization IDs rather than organization objects.
// Existence and current membership are resolved by application ports.
type Scope struct {
	kind          ScopeKind
	organizations []string
	descendants   bool
}

func NewScope(kind ScopeKind, organizations []string, descendants bool) (Scope, error) {
	switch kind {
	case ScopeSelf, ScopeOrganization, ScopeSubtree, ScopeAll:
		if len(organizations) != 0 || descendants {
			return Scope{}, ErrInvalidScope
		}
		return Scope{kind: kind}, nil
	case ScopeCustom:
		if len(organizations) == 0 || len(organizations) > 1000 {
			return Scope{}, ErrInvalidScope
		}
		ids := slices.Clone(organizations)
		slices.Sort(ids)
		for i, id := range ids {
			if !uuidPattern.MatchString(id) || (i > 0 && id == ids[i-1]) {
				return Scope{}, ErrInvalidScope
			}
		}
		return Scope{kind: kind, organizations: ids, descendants: descendants}, nil
	default:
		return Scope{}, ErrInvalidScope
	}
}

func (s Scope) Kind() ScopeKind           { return s.kind }
func (s Scope) Organizations() []string   { return slices.Clone(s.organizations) }
func (s Scope) IncludesDescendants() bool { return s.descendants }

type Role struct {
	id          string
	name        string
	permissions []PermissionCode
	scope       Scope
	enabled     bool
	builtIn     bool
	version     int64
}

// NewRole creates a normal role; built-in role restoration is a separate,
// explicit operation so request data cannot create protected roles.
func NewRole(id, name string, permissions []PermissionCode, scope Scope) (Role, error) {
	return restoreRole(id, name, permissions, scope, true, false, 1)
}

// RestoreRole validates persisted state before reconstituting an aggregate.
func RestoreRole(id, name string, permissions []PermissionCode, scope Scope, enabled, builtIn bool, version int64) (Role, error) {
	return restoreRole(id, name, permissions, scope, enabled, builtIn, version)
}

func restoreRole(id, name string, permissions []PermissionCode, scope Scope, enabled, builtIn bool, version int64) (Role, error) {
	name = strings.TrimSpace(name)
	if !uuidPattern.MatchString(id) || name == "" || utf8.RuneCountInString(name) > 180 || version < 1 {
		return Role{}, ErrInvalidRole
	}
	if _, err := NewScope(scope.kind, scope.organizations, scope.descendants); err != nil {
		return Role{}, err
	}
	if len(permissions) == 0 || len(permissions) > 1000 {
		return Role{}, ErrInvalidRole
	}
	values := slices.Clone(permissions)
	slices.Sort(values)
	for i, p := range values {
		if _, err := NewPermissionCode(string(p)); err != nil || (i > 0 && p == values[i-1]) {
			return Role{}, ErrInvalidRole
		}
	}
	return Role{id: id, name: name, permissions: values, scope: scope, enabled: enabled, builtIn: builtIn, version: version}, nil
}

func (r Role) ID() string                    { return r.id }
func (r Role) Name() string                  { return r.name }
func (r Role) Permissions() []PermissionCode { return slices.Clone(r.permissions) }
func (r Role) Scope() Scope {
	return Scope{kind: r.scope.kind, organizations: slices.Clone(r.scope.organizations), descendants: r.scope.descendants}
}
func (r Role) Enabled() bool  { return r.enabled }
func (r Role) BuiltIn() bool  { return r.builtIn }
func (r Role) Version() int64 { return r.version }

// Revise returns a new aggregate after an optimistic-version check.
func (r Role) Revise(expectedVersion int64, name string, permissions []PermissionCode, scope Scope) (Role, error) {
	if r.builtIn {
		return Role{}, ErrProtectedRole
	}
	if expectedVersion != r.version {
		return Role{}, ErrVersionConflict
	}
	return restoreRole(r.id, name, permissions, scope, r.enabled, false, r.version+1)
}

func (r Role) SetEnabled(expectedVersion int64, enabled bool) (Role, error) {
	if r.builtIn {
		return Role{}, ErrProtectedRole
	}
	if expectedVersion != r.version {
		return Role{}, ErrVersionConflict
	}
	if r.enabled == enabled {
		return r, nil
	}
	return restoreRole(r.id, r.name, r.permissions, r.scope, enabled, false, r.version+1)
}

// CheckDelete validates only aggregate rules. A repository must recheck the
// assignment count and version in the same transaction as the deletion.
func (r Role) CheckDelete(expectedVersion int64, activeAssignments int) error {
	if r.builtIn {
		return ErrProtectedRole
	}
	if expectedVersion != r.version {
		return ErrVersionConflict
	}
	if activeAssignments < 0 {
		return ErrInvalidRole
	}
	if activeAssignments > 0 {
		return ErrRoleAssigned
	}
	return nil
}
