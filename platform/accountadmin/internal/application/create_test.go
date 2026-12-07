package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/nexxus-io/keel/platform/accountadmin/internal/application"
)

var denied = errors.New("denied")

type fakePreparer struct{ calls int }

func (p *fakePreparer) Prepare(string, string) (application.Prepared, error) {
	p.calls++
	return fakePrepared{}, nil
}

type fakePrepared struct{}

func (fakePrepared) ID() string    { return "id" }
func (fakePrepared) Login() string { return "login" }

type denyingRunner struct{}

func (denyingRunner) Within(ctx context.Context, fn func(application.Transaction) error) error {
	return fn(denyingTx{})
}

type denyingTx struct{}

func (denyingTx) AuthorizeCreate(context.Context) error              { return denied }
func (denyingTx) Insert(context.Context, application.Prepared) error { panic("unauthorized insert") }
func (denyingTx) AuditCreate(context.Context, string) error          { panic("unauthorized audit") }
func TestUnauthorizedCreationDoesNotHashPassword(t *testing.T) {
	p := &fakePreparer{}
	service, err := application.NewCreator(p, denyingRunner{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Create(context.Background(), "login", "password"); !errors.Is(err, denied) {
		t.Fatalf("expected denial: %v", err)
	}
	if p.calls != 0 {
		t.Fatal("password prepared before authorization")
	}
}
