package accountadmin

import (
	"context"

	"github.com/nexxus-io/keel/platform/accountadmin/internal/application"
	"github.com/nexxus-io/keel/platform/authorization"
	"github.com/nexxus-io/keel/platform/identity"
)

var ErrInvalidProfileInput = application.ErrInvalidProfileInput

type Profile struct {
	DisplayName, Email, Phone string
	Version                   int64
}

func (m *Module) UpdateProfile(ctx context.Context, p identity.Principal, id string, profile Profile) (int64, error) {
	if err := m.Ready(ctx); err != nil {
		return 0, err
	}
	service, err := application.NewProfileService(runner{m.authorization, m.identities, p})
	if err != nil {
		return 0, err
	}
	return service.Update(ctx, id, application.Profile{DisplayName: profile.DisplayName, Email: profile.Email, Phone: profile.Phone, Version: profile.Version})
}

type profileTransaction struct {
	tx       authorization.SQLTransaction
	decision *authorization.AccountProfileDecision
	identity *identity.Runtime
}

func (r runner) WithinProfile(ctx context.Context, id string, fn func(application.ProfileTransaction) error) error {
	return r.auth.WithinAccountProfileWrite(ctx, r.principal, id, func(tx authorization.SQLTransaction, d *authorization.AccountProfileDecision, _ identity.TargetAccount) error {
		return fn(profileTransaction{tx: tx, decision: d, identity: r.identity})
	})
}
func (t profileTransaction) AuthorizeProfile(ctx context.Context) error {
	return t.decision.Require(ctx)
}
func (t profileTransaction) UpdateProfile(ctx context.Context, id string, p application.Profile) (int64, error) {
	return t.identity.UpdateProfileInTransaction(ctx, t.tx, id, p.Version, identity.Profile{DisplayName: p.DisplayName, Email: p.Email, Phone: p.Phone})
}
func (t profileTransaction) AuditProfile(ctx context.Context) error { return t.decision.Record(ctx) }
