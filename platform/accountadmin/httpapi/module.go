// Package httpapi provides the optional account administration HTTP adapter.
package httpapi

import (
	"context"
	"errors"
	"github.com/gin-gonic/gin"
	"net/http"

	"github.com/nexxus-io/keel/foundation/module"
	"github.com/nexxus-io/keel/platform/accountadmin"
	httpadapter "github.com/nexxus-io/keel/platform/accountadmin/internal/interfaces/http"
	"github.com/nexxus-io/keel/platform/authorization"
	"github.com/nexxus-io/keel/platform/identity"
)

type Module struct {
	handler  *httpadapter.Handler
	ids      *identity.Runtime
	accounts *accountadmin.Module
}

func New(ids *identity.Runtime, accounts *accountadmin.Module) (*Module, error) {
	if ids == nil || accounts == nil || !accounts.UsesIdentity(ids) {
		return nil, errors.New("matching identity and account administration are required")
	}
	h, err := httpadapter.New(&authenticator{ids: ids, accounts: accounts})
	if err != nil {
		return nil, err
	}
	return &Module{handler: h, ids: ids, accounts: accounts}, nil
}
func (*Module) Name() string                { return "account-admin-http" }
func (*Module) HTTPPrefix() string          { return "/api/v1/accounts" }
func (*Module) Requires() []string          { return []string{"identity", "account-admin"} }
func (*Module) Start(context.Context) error { return nil }
func (*Module) Stop(context.Context) error  { return nil }
func (m *Module) DependencyBindings() []module.Module {
	return []module.Module{m.ids.Module(), m.accounts}
}
func (m *Module) RegisterRoutes(r module.Router) error {
	if err := m.handler.Register(r); err != nil {
		return err
	}
	if m.ids.PolicyState() == nil {
		return nil
	}
	if err := r.Handle(http.MethodDelete, "/:id/sessions", m.ids.Middleware(), m.revokeSessions); err != nil {
		return err
	}
	return r.Handle(http.MethodDelete, "/:id/sessions/:sid", m.ids.Middleware(), m.revokeSessions)
}
func (m *Module) revokeSessions(c *gin.Context) {
	if values := c.Request.Header.Values("X-Keel-Request"); len(values) != 1 || values[0] != "1" {
		c.JSON(403, gin.H{"code": "csrf_rejected"})
		return
	}
	ctx := c.Request.Context()
	p, err := m.ids.CurrentPrincipal(ctx)
	if err == nil {
		err = m.accounts.RevokeSessions(ctx, p, c.Param("id"), c.Param("sid"))
	}
	switch {
	case errors.Is(err, authorization.ErrForbidden):
		c.JSON(403, gin.H{"code": "forbidden"})
	case errors.Is(err, authorization.ErrInvalidTarget) || errors.Is(err, identity.ErrInvalidAccountInput):
		c.JSON(400, gin.H{"code": "invalid_input"})
	case errors.Is(err, identity.ErrInvalidSession):
		c.JSON(401, gin.H{"code": "unauthenticated"})
	case err != nil:
		c.JSON(503, gin.H{"code": "identity_unavailable"})
	default:
		c.Status(204)
	}
}

type authenticator struct {
	ids      *identity.Runtime
	accounts *accountadmin.Module
}

func (a *authenticator) Authenticate(ctx context.Context, token string) (httpadapter.Session, error) {
	p, err := a.ids.Authenticate(ctx, token)
	if errors.Is(err, identity.ErrInvalidSession) {
		return nil, httpadapter.ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	return &session{accounts: a.accounts, principal: p}, nil
}

type session struct {
	accounts  *accountadmin.Module
	principal identity.Principal
}

func (s *session) Create(ctx context.Context, login, password string) (httpadapter.Account, error) {
	account, err := s.accounts.Create(ctx, s.principal, login, password)
	switch {
	case err == nil:
		return httpadapter.Account{ID: account.ID, Login: account.Login}, nil
	case errors.Is(err, identity.ErrInvalidSession):
		return httpadapter.Account{}, httpadapter.ErrUnauthenticated
	case errors.Is(err, authorization.ErrForbidden):
		return httpadapter.Account{}, httpadapter.ErrForbidden
	case errors.Is(err, identity.ErrInvalidAccountInput):
		return httpadapter.Account{}, httpadapter.ErrInvalidInput
	case errors.Is(err, identity.ErrLoginTaken):
		return httpadapter.Account{}, httpadapter.ErrLoginTaken
	default:
		return httpadapter.Account{}, err
	}
}
func (s *session) List(ctx context.Context, q httpadapter.Query) (httpadapter.Page, error) {
	page, err := s.accounts.List(ctx, s.principal, accountadmin.AccountQuery{Search: q.Search, After: q.After, Limit: q.Limit})
	if err != nil {
		switch {
		case errors.Is(err, identity.ErrInvalidSession):
			return httpadapter.Page{}, httpadapter.ErrUnauthenticated
		case errors.Is(err, authorization.ErrForbidden):
			return httpadapter.Page{}, httpadapter.ErrForbidden
		case errors.Is(err, identity.ErrInvalidAccountQuery), errors.Is(err, accountadmin.ErrInvalidQuery):
			return httpadapter.Page{}, httpadapter.ErrInvalidQuery
		case errors.Is(err, accountadmin.ErrQueryTooBroad):
			return httpadapter.Page{}, httpadapter.ErrQueryTooBroad
		default:
			return httpadapter.Page{}, err
		}
	}
	result := httpadapter.Page{Accounts: make([]httpadapter.AccountSummary, 0, len(page.Accounts)), NextAfter: page.NextAfter, CanCreate: page.CanCreate}
	for _, a := range page.Accounts {
		result.Accounts = append(result.Accounts, httpadapter.AccountSummary{ID: a.ID, Login: a.Login, DisplayName: a.DisplayName, Email: a.Email, Phone: a.Phone, ProfileVersion: a.ProfileVersion, Enabled: a.Enabled, SuperAdmin: a.SuperAdmin, MustChangePassword: a.MustChangePassword, Version: a.Version, CanUpdate: a.CanUpdate, CanChangeStatus: a.CanChangeStatus, CanResetPassword: a.CanResetPassword, CanAssignRoles: a.CanAssignRoles, MayManageMembership: a.MayManageMembership})
	}
	return result, nil
}

func (s *session) SetEnabled(ctx context.Context, id string, version int64, enabled bool) (httpadapter.StatusResult, error) {
	result, err := s.accounts.SetEnabled(ctx, s.principal, id, version, enabled)
	switch {
	case err == nil:
		return httpadapter.StatusResult{ID: result.ID, Enabled: result.Enabled, Version: result.Version, Changed: result.Changed}, nil
	case errors.Is(err, identity.ErrInvalidSession):
		return httpadapter.StatusResult{}, httpadapter.ErrUnauthenticated
	case errors.Is(err, authorization.ErrForbidden):
		return httpadapter.StatusResult{}, httpadapter.ErrForbidden
	case errors.Is(err, authorization.ErrInvalidTarget), errors.Is(err, accountadmin.ErrInvalidStatusInput):
		return httpadapter.StatusResult{}, httpadapter.ErrInvalidInput
	case errors.Is(err, accountadmin.ErrAccountVersionConflict), errors.Is(err, identity.ErrAccountStateConflict):
		return httpadapter.StatusResult{}, httpadapter.ErrVersionConflict
	default:
		return httpadapter.StatusResult{}, err
	}
}

func (s *session) ResetPassword(ctx context.Context, id string, version int64, secret string) error {
	err := s.accounts.ResetPassword(ctx, s.principal, id, version, secret)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, identity.ErrInvalidSession):
		return httpadapter.ErrUnauthenticated
	case errors.Is(err, authorization.ErrForbidden):
		return httpadapter.ErrForbidden
	case errors.Is(err, authorization.ErrInvalidTarget), errors.Is(err, accountadmin.ErrInvalidPasswordInput), errors.Is(err, identity.ErrInvalidAccountInput):
		return httpadapter.ErrInvalidInput
	case errors.Is(err, accountadmin.ErrAccountVersionConflict), errors.Is(err, identity.ErrAccountStateConflict):
		return httpadapter.ErrVersionConflict
	default:
		return err
	}
}

// NavigationEntries declares the workbench entry owned by this HTTP adapter.
func (*Module) NavigationEntries() []module.NavigationEntry {
	return []module.NavigationEntry{{ID: "users", Title: "用户管理", Path: "/system/users", Permission: "user.read", Order: 10}}
}

func (s *session) UpdateProfile(ctx context.Context, id string, p httpadapter.Profile) (int64, error) {
	version, err := s.accounts.UpdateProfile(ctx, s.principal, id, accountadmin.Profile{DisplayName: p.DisplayName, Email: p.Email, Phone: p.Phone, Version: p.Version})
	switch {
	case err == nil:
		return version, nil
	case errors.Is(err, identity.ErrInvalidSession):
		return 0, httpadapter.ErrUnauthenticated
	case errors.Is(err, authorization.ErrForbidden):
		return 0, httpadapter.ErrForbidden
	case errors.Is(err, authorization.ErrInvalidTarget), errors.Is(err, identity.ErrInvalidProfile), errors.Is(err, accountadmin.ErrInvalidProfileInput):
		return 0, httpadapter.ErrInvalidInput
	case errors.Is(err, identity.ErrProfileVersionConflict):
		return 0, httpadapter.ErrProfileVersionConflict
	default:
		return 0, err
	}
}
