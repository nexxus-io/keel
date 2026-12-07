package application_test

import (
	"context"
	"errors"
	"github.com/nexxus-io/keel/platform/accountadmin/internal/application"
	"testing"
)

type deniedPasswordPreparer struct{ calls int }

func (p *deniedPasswordPreparer) PreparePassword(string) (application.PasswordToken, error) {
	p.calls++
	return nil, errors.New("unexpected preparation")
}

type deniedPasswordRunner struct{}

func (deniedPasswordRunner) WithinPasswordReset(ctx context.Context, _ string, fn func(application.PasswordTransaction, application.TargetStatus) error) error {
	return fn(deniedPasswordTx{}, application.TargetStatus{ID: "target", Version: 1})
}

type deniedPasswordTx struct{}

func (deniedPasswordTx) AuthorizePasswordReset(context.Context) error { return denied }
func (deniedPasswordTx) ResetPassword(context.Context, string, int64, application.PasswordToken) error {
	panic("unauthorized reset")
}
func (deniedPasswordTx) AuditPasswordReset(context.Context) error { panic("unauthorized audit") }
func TestUnauthorizedResetDoesNotHashPassword(t *testing.T) {
	p := &deniedPasswordPreparer{}
	service, err := application.NewPasswordService(p, deniedPasswordRunner{})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Reset(context.Background(), "target", 1, "password"); !errors.Is(err, denied) {
		t.Fatalf("expected denial: %v", err)
	}
	if p.calls != 0 {
		t.Fatal("password prepared before authorization")
	}
}
