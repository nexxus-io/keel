package postgres

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/nexxus-io/keel/platform/organization/internal/domain"
)

// PrimaryOrganization returns an empty ID if there are no active memberships.
// A malformed selection or an inactive primary fails closed. The tree lock
// acquired by NewHierarchy also serializes membership changes.
func (h *Hierarchy) PrimaryOrganization(ctx context.Context, accountID string) (string, error) {
	if !domain.ValidAccountID(accountID) {
		return "", domain.ErrInvalidMembership
	}
	var total, primaries int
	var primary string
	err := h.tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER(WHERE is_primary), COALESCE(min(organization_id::text) FILTER(WHERE is_primary),'')
		FROM organization.memberships WHERE account_id=$1 AND ended_at IS NULL`, accountID).Scan(&total, &primaries, &primary)
	if err != nil {
		return "", err
	}
	if total == 0 {
		return "", nil
	}
	if primaries != 1 {
		return "", domain.ErrInvalidMembership
	}
	active, err := h.Active(ctx, primary)
	if err != nil {
		return "", err
	}
	if !active {
		return "", domain.ErrInvalidMembership
	}
	return primary, nil
}

// ReplaceMemberships is an internal storage primitive, not an authorized API.
// The caller must verify and lock the target account before taking the tree
// lock, authorize the complete change, and write audit in the same transaction.
// expected=0 creates a selection; otherwise it is an optimistic version.
// Membership IDs are retained for organizations that remain selected.
func (t *TreeTx) ReplaceMemberships(ctx context.Context, accountID string, expected int64, selection domain.MembershipSelection) (int64, bool, error) {
	if !domain.ValidAccountID(accountID) || expected < 0 {
		return 0, false, domain.ErrInvalidMembership
	}
	ids := selection.Organizations()
	if _, err := domain.NewMembershipSelection(selection.Primary(), ids); err != nil {
		return 0, false, err
	}
	h := &Hierarchy{tx: t.tx}
	for _, id := range ids {
		active, err := h.Active(ctx, id)
		if err != nil {
			return 0, false, err
		}
		if !active {
			return 0, false, domain.ErrNotFound
		}
	}
	var version int64
	err := t.tx.QueryRow(ctx, `SELECT version FROM organization.membership_sets WHERE account_id=$1 FOR UPDATE`, accountID).Scan(&version)
	created := false
	if errors.Is(err, pgx.ErrNoRows) {
		if expected != 0 {
			return 0, false, domain.ErrVersion
		}
		if _, err := t.tx.Exec(ctx, `INSERT INTO organization.membership_sets(account_id,version) VALUES($1,1)`, accountID); err != nil {
			return 0, false, err
		}
		version = 1
		created = true
	} else if err != nil {
		return 0, false, err
	} else if version != expected {
		return 0, false, domain.ErrVersion
	}
	rows, err := t.tx.Query(ctx, `SELECT organization_id::text,is_primary FROM organization.memberships WHERE account_id=$1 AND ended_at IS NULL ORDER BY organization_id`, accountID)
	if err != nil {
		return 0, false, err
	}
	current := []string{}
	existing := map[string]bool{}
	var primary string
	primaryCount := 0
	for rows.Next() {
		var id string
		var isPrimary bool
		if err := rows.Scan(&id, &isPrimary); err != nil {
			rows.Close()
			return 0, false, err
		}
		current = append(current, id)
		existing[id] = true
		if isPrimary {
			primary = id
			primaryCount++
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, false, err
	}
	rows.Close()
	if (len(current) > 0 && primaryCount != 1) || primaryCount > 1 {
		return 0, false, domain.ErrInvalidMembership
	}
	if !created && primary == selection.Primary() && slices.Equal(current, ids) {
		return version, false, nil
	}
	if _, err := t.tx.Exec(ctx, `UPDATE organization.memberships SET is_primary=false WHERE account_id=$1 AND ended_at IS NULL AND is_primary`, accountID); err != nil {
		return 0, false, err
	}
	for _, id := range current {
		if !slices.Contains(ids, id) {
			if _, err := t.tx.Exec(ctx, `UPDATE organization.memberships SET ended_at=clock_timestamp() WHERE account_id=$1 AND organization_id=$2 AND ended_at IS NULL`, accountID, id); err != nil {
				return 0, false, err
			}
		}
	}
	for _, id := range ids {
		if !existing[id] {
			membershipID, err := newMembershipID()
			if err != nil {
				return 0, false, err
			}
			if _, err := t.tx.Exec(ctx, `INSERT INTO organization.memberships(id,account_id,organization_id) VALUES($1,$2,$3)`, membershipID, accountID, id); err != nil {
				return 0, false, err
			}
		}
	}
	if selection.Primary() != "" {
		tag, err := t.tx.Exec(ctx, `UPDATE organization.memberships SET is_primary=true WHERE account_id=$1 AND organization_id=$2 AND ended_at IS NULL`, accountID, selection.Primary())
		if err != nil {
			return 0, false, err
		}
		if tag.RowsAffected() != 1 {
			return 0, false, domain.ErrInvalidMembership
		}
	}
	if !created {
		tag, err := t.tx.Exec(ctx, `UPDATE organization.membership_sets SET version=version+1 WHERE account_id=$1 AND version=$2`, accountID, version)
		if err != nil {
			return 0, false, err
		}
		if tag.RowsAffected() != 1 {
			return 0, false, domain.ErrVersion
		}
		version++
	}
	return version, true, nil
}

func newMembershipID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", errors.New("cannot generate membership ID")
	}
	id[6] = (id[6] & 0x0f) | 0x40
	id[8] = (id[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:]), nil
}

// LoadMemberships returns the complete current selection under the tree lock.
// It fails closed for inconsistent versions, primary flags or inactive units.
func (t *TreeTx) LoadMemberships(ctx context.Context, accountID string) (int64, domain.MembershipSelection, error) {
	if !domain.ValidAccountID(accountID) {
		return 0, domain.MembershipSelection{}, domain.ErrInvalidMembership
	}
	var version int64
	err := t.tx.QueryRow(ctx, `SELECT version FROM organization.membership_sets WHERE account_id=$1 FOR UPDATE`, accountID).Scan(&version)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, domain.MembershipSelection{}, err
	}
	missing := errors.Is(err, pgx.ErrNoRows)
	rows, err := t.tx.Query(ctx, `SELECT organization_id::text,is_primary FROM organization.memberships WHERE account_id=$1 AND ended_at IS NULL ORDER BY organization_id`, accountID)
	if err != nil {
		return 0, domain.MembershipSelection{}, err
	}
	ids := []string{}
	primary := ""
	count := 0
	for rows.Next() {
		var id string
		var isPrimary bool
		if err := rows.Scan(&id, &isPrimary); err != nil {
			rows.Close()
			return 0, domain.MembershipSelection{}, err
		}
		ids = append(ids, id)
		if isPrimary {
			count++
			primary = id
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, domain.MembershipSelection{}, err
	}
	rows.Close()
	if (missing && len(ids) > 0) || count > 1 || (len(ids) > 0 && count != 1) {
		return 0, domain.MembershipSelection{}, domain.ErrInvalidMembership
	}
	selection, err := domain.NewMembershipSelection(primary, ids)
	if err != nil {
		return 0, domain.MembershipSelection{}, err
	}
	h := &Hierarchy{tx: t.tx}
	for _, id := range ids {
		active, err := h.Active(ctx, id)
		if err != nil {
			return 0, domain.MembershipSelection{}, err
		}
		if !active {
			return 0, domain.MembershipSelection{}, domain.ErrInvalidMembership
		}
	}
	return version, selection, nil
}
