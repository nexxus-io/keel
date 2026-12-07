package domain

import (
	"errors"
	"slices"
)

var ErrInvalidMembership = errors.New("invalid organization membership selection")

// MembershipSelection is an immutable selection of active organizations.
// A nonempty selection has exactly one primary organization.
type MembershipSelection struct {
	primary       string
	organizations []string
}

func NewMembershipSelection(primary string, organizations []string) (MembershipSelection, error) {
	if len(organizations) > 1000 || (len(organizations) == 0 && primary != "") || (len(organizations) > 0 && !uuid.MatchString(primary)) {
		return MembershipSelection{}, ErrInvalidMembership
	}
	ids := slices.Clone(organizations)
	slices.Sort(ids)
	for i, id := range ids {
		if !uuid.MatchString(id) || (i > 0 && id == ids[i-1]) {
			return MembershipSelection{}, ErrInvalidMembership
		}
	}
	if len(ids) > 0 && !slices.Contains(ids, primary) {
		return MembershipSelection{}, ErrInvalidMembership
	}
	return MembershipSelection{primary: primary, organizations: ids}, nil
}

func (m MembershipSelection) Primary() string         { return m.primary }
func (m MembershipSelection) Organizations() []string { return slices.Clone(m.organizations) }

func ValidAccountID(id string) bool { return uuid.MatchString(id) }
