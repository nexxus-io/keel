package authorization

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nexxus-io/keel/platform/authorization/internal/domain"
	authpg "github.com/nexxus-io/keel/platform/authorization/internal/infrastructure/postgres"
)

var ErrPermissionPreviewLimit = authpg.ErrPermissionPreviewLimit

type PermissionUpgradeFinding struct {
	RoleID               string   `json:"role_id"`
	Version              int64    `json:"version"`
	Enabled              bool     `json:"enabled"`
	Assignments          int64    `json:"assignments"`
	MissingPrerequisites []string `json:"missing_prerequisites"`
	UnknownPermissions   []string `json:"unknown_permissions"`
}
type PermissionUpgradeReport struct {
	Compatible   bool                       `json:"compatible"`
	RolesScanned int                        `json:"roles_scanned"`
	Findings     []PermissionUpgradeFinding `json:"findings"`
}

// PreviewPermissionUpgrade is an operator-facing database maintenance API,
// not an authorization API. The caller must control DB credentials and report
// access, choose the exact target module definitions, and coordinate writes.
// It does not audit, grant permissions, or modify the database.
func PreviewPermissionUpgrade(ctx context.Context, pool *pgxpool.Pool, definitions []PermissionDefinition) (PermissionUpgradeReport, error) {
	if pool == nil {
		return PermissionUpgradeReport{}, errors.New("database pool required")
	}
	catalogue, err := newCatalogue(definitions)
	if err != nil {
		return PermissionUpgradeReport{}, err
	}
	report := PermissionUpgradeReport{Compatible: true, Findings: []PermissionUpgradeFinding{}}
	err = authpg.VisitPermissionSnapshots(ctx, pool, func(role authpg.RolePermissionSnapshot) error {
		if !domain.ValidRoleID(role.ID) || role.Version < 1 || role.Assignments < 0 {
			return domain.ErrInvalidRole
		}
		codes := make([]domain.PermissionCode, len(role.Permissions))
		for i, code := range role.Permissions {
			codes[i] = domain.PermissionCode(code)
		}
		missing, unknown, err := catalogue.InspectGrantedPrerequisites(codes)
		if err != nil {
			return err
		}
		report.RolesScanned++
		if len(missing) == 0 && len(unknown) == 0 {
			return nil
		}
		if len(missing) > 0 {
			report.Compatible = false
		}
		finding := PermissionUpgradeFinding{RoleID: role.ID, Version: role.Version, Enabled: role.Enabled, Assignments: role.Assignments, MissingPrerequisites: make([]string, 0, len(missing)), UnknownPermissions: make([]string, 0, len(unknown))}
		for _, code := range missing {
			finding.MissingPrerequisites = append(finding.MissingPrerequisites, string(code))
		}
		for _, code := range unknown {
			finding.UnknownPermissions = append(finding.UnknownPermissions, string(code))
		}
		report.Findings = append(report.Findings, finding)
		return nil
	})
	if err != nil {
		return PermissionUpgradeReport{}, err
	}
	return report, nil
}
