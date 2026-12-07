// Package pglocks allocates PostgreSQL advisory locks owned by platform
// contexts. Values are part of the deployment protocol: changing one requires
// an explicit compatibility and mixed-version rollout plan.
package pglocks

const (
	IdentityMigration      int64 = 6549132601
	IdentityBootstrap      int64 = 6549132602
	OrganizationMigration  int64 = 6549132701
	OrganizationTree       int64 = 6549132702
	AuditMigration         int64 = 6549132801
	AuthorizationMigration int64 = 6549132901
	AuthorizationRoles     int64 = 6549132902
	NavigationMigration    int64 = 6549133101
	NavigationConfig       int64 = 6549133102
)
