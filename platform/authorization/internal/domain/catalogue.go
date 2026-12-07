package domain

import (
	"errors"
	"slices"
)

var (
	ErrDuplicatePermission          = errors.New("duplicate permission definition")
	ErrUnknownPermission            = errors.New("unknown permission")
	ErrPermissionCycle              = errors.New("permission dependency cycle")
	ErrPermissionDefinitionMismatch = errors.New("permission definition does not match catalogue")
	ErrRolePermissionState          = errors.New("assigned role is missing permission prerequisites")
	ErrInactiveRolePermissions      = errors.New("role has inactive permissions")
)

// PermissionDefinition is supplied by application composition. Dependencies
// are explicit; a naming convention alone does not grant additional access.
type PermissionDefinition struct {
	Code     PermissionCode
	Requires []PermissionCode
}

// Catalogue is an immutable snapshot of registered permission definitions.
type Catalogue struct {
	definitions map[PermissionCode][]PermissionCode
}

func NewCatalogue(definitions []PermissionDefinition) (*Catalogue, error) {
	catalogue := &Catalogue{definitions: make(map[PermissionCode][]PermissionCode, len(definitions))}
	for _, definition := range definitions {
		if _, err := NewPermissionCode(string(definition.Code)); err != nil {
			return nil, err
		}
		if _, exists := catalogue.definitions[definition.Code]; exists {
			return nil, ErrDuplicatePermission
		}
		requires := slices.Clone(definition.Requires)
		slices.Sort(requires)
		for i, dependency := range requires {
			if _, err := NewPermissionCode(string(dependency)); err != nil {
				return nil, err
			}
			if i > 0 && dependency == requires[i-1] {
				return nil, ErrDuplicatePermission
			}
		}
		catalogue.definitions[definition.Code] = requires
	}
	visited := make(map[PermissionCode]uint8, len(definitions))
	var visit func(PermissionCode) error
	visit = func(code PermissionCode) error {
		switch visited[code] {
		case 1:
			return ErrPermissionCycle
		case 2:
			return nil
		}
		requires, ok := catalogue.definitions[code]
		if !ok {
			return ErrUnknownPermission
		}
		visited[code] = 1
		for _, dependency := range requires {
			if err := visit(dependency); err != nil {
				return err
			}
		}
		visited[code] = 2
		return nil
	}
	for code := range catalogue.definitions {
		if err := visit(code); err != nil {
			return nil, err
		}
	}
	return catalogue, nil
}

// Equal compares complete immutable definitions including direct prerequisites.
func (c *Catalogue) Equal(other *Catalogue) bool {
	if c == nil || other == nil {
		return false
	}
	if len(c.definitions) != len(other.definitions) {
		return false
	}
	for code, requires := range c.definitions {
		otherRequires, ok := other.definitions[code]
		if !ok || !slices.Equal(requires, otherRequires) {
			return false
		}
	}
	return true
}

// Codes returns a sorted detached list for trusted authorization adapters.
func (c *Catalogue) Codes() []PermissionCode {
	if c == nil {
		return nil
	}
	codes := make([]PermissionCode, 0, len(c.definitions))
	for code := range c.definitions {
		codes = append(codes, code)
	}
	slices.Sort(codes)
	return codes
}

// Definitions returns sorted, detached definitions for authenticated role
// management. The caller must authorize access before exposing this snapshot.
func (c *Catalogue) Definitions() []PermissionDefinition {
	if c == nil {
		return nil
	}
	codes := c.Codes()
	result := make([]PermissionDefinition, 0, len(codes))
	for _, code := range codes {
		result = append(result, PermissionDefinition{Code: code, Requires: slices.Clone(c.definitions[code])})
	}
	return result
}

// ValidateDefinition checks the direct prerequisites of a trusted contributor
// against the immutable assembled catalogue. Exact equality makes differing
// module versions fail at construction rather than silently weakening policy.
func (c *Catalogue) ValidateDefinition(definition PermissionDefinition) error {
	if c == nil {
		return ErrUnknownPermission
	}
	if _, err := NewPermissionCode(string(definition.Code)); err != nil {
		return err
	}
	registered, ok := c.definitions[definition.Code]
	if !ok {
		return ErrUnknownPermission
	}
	expected := slices.Clone(definition.Requires)
	slices.Sort(expected)
	for i, dependency := range expected {
		if _, err := NewPermissionCode(string(dependency)); err != nil {
			return err
		}
		if i > 0 && dependency == expected[i-1] {
			return ErrDuplicatePermission
		}
	}
	if !slices.Equal(registered, expected) {
		return ErrPermissionDefinitionMismatch
	}
	return nil
}

// ValidateGrantedPrerequisites checks current definitions against one stored
// role. Unknown codes may belong to an omitted module and grant no known
// action; they are left intact. Known prerequisites must be present in the
// same role so a different scope cannot complete the grant implicitly.
func (c *Catalogue) ValidateGrantedPrerequisites(granted []PermissionCode) error {
	missing, _, err := c.InspectGrantedPrerequisites(granted)
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		return ErrRolePermissionState
	}
	return nil
}

// InspectGrantedPrerequisites returns detached, sorted missing prerequisites and
// unknown codes. It never grants the missing permissions or modifies state.
func (c *Catalogue) InspectGrantedPrerequisites(granted []PermissionCode) (missing, unknown []PermissionCode, err error) {
	if c == nil {
		return nil, nil, ErrUnknownPermission
	}
	set := make(map[PermissionCode]bool, len(granted))
	for _, code := range granted {
		if _, err := NewPermissionCode(string(code)); err != nil {
			return nil, nil, err
		}
		if set[code] {
			return nil, nil, ErrDuplicatePermission
		}
		set[code] = true
	}
	missingSet := map[PermissionCode]bool{}
	visited := map[PermissionCode]bool{}
	var visit func(PermissionCode)
	visit = func(code PermissionCode) {
		if visited[code] {
			return
		}
		visited[code] = true
		for _, required := range c.definitions[code] {
			if !set[required] {
				missingSet[required] = true
			}
			visit(required)
		}
	}
	for _, code := range granted {
		if _, known := c.definitions[code]; !known {
			unknown = append(unknown, code)
			continue
		}
		visit(code)
	}
	for code := range missingSet {
		missing = append(missing, code)
	}
	slices.Sort(missing)
	slices.Sort(unknown)
	return missing, unknown, nil
}

// ResolveForRevision permits retaining an already stored inactive permission,
// but never introduces an unknown code. The caller must separately ensure the
// scope cannot change while inactive permissions are retained.
func (c *Catalogue) ResolveForRevision(requested, current []PermissionCode) ([]PermissionCode, bool, error) {
	if c == nil {
		return nil, false, ErrUnknownPermission
	}
	prior := make(map[PermissionCode]bool, len(current))
	for _, code := range current {
		prior[code] = true
	}
	seen := make(map[PermissionCode]bool, len(requested))
	known, retained := []PermissionCode{}, []PermissionCode{}
	for _, code := range requested {
		if _, err := NewPermissionCode(string(code)); err != nil {
			return nil, false, err
		}
		if seen[code] {
			return nil, false, ErrDuplicatePermission
		}
		seen[code] = true
		if _, ok := c.definitions[code]; ok {
			known = append(known, code)
			continue
		}
		if !prior[code] {
			return nil, false, ErrUnknownPermission
		}
		retained = append(retained, code)
	}
	resolved, err := c.Resolve(known)
	if err != nil {
		return nil, false, err
	}
	resolved = append(resolved, retained...)
	slices.Sort(resolved)
	return resolved, len(retained) != 0, nil
}

// ValidateActivatable requires every grant to be known and complete before a
// role is newly assigned or enabled. Existing inactive grants remain stored.
func (c *Catalogue) ValidateActivatable(granted []PermissionCode) error {
	missing, unknown, err := c.InspectGrantedPrerequisites(granted)
	if err != nil {
		return err
	}
	if len(unknown) != 0 {
		return ErrInactiveRolePermissions
	}
	if len(missing) != 0 {
		return ErrRolePermissionState
	}
	return nil
}

// Resolve validates requested codes and adds their transitive prerequisites.
// The result is sorted and detached from the catalogue's internal state.
func (c *Catalogue) Resolve(requested []PermissionCode) ([]PermissionCode, error) {
	if c == nil {
		return nil, ErrUnknownPermission
	}
	selected := make(map[PermissionCode]bool)
	var add func(PermissionCode) error
	add = func(code PermissionCode) error {
		requires, ok := c.definitions[code]
		if !ok {
			return ErrUnknownPermission
		}
		if selected[code] {
			return nil
		}
		selected[code] = true
		for _, dependency := range requires {
			if err := add(dependency); err != nil {
				return err
			}
		}
		return nil
	}
	requestedSet := make(map[PermissionCode]bool, len(requested))
	for _, code := range requested {
		if requestedSet[code] {
			return nil, ErrDuplicatePermission
		}
		requestedSet[code] = true
		if err := add(code); err != nil {
			return nil, err
		}
	}
	result := make([]PermissionCode, 0, len(selected))
	for code := range selected {
		result = append(result, code)
	}
	slices.Sort(result)
	return result, nil
}
