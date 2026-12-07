package application_test

import (
	"context"
	"errors"
	"fmt"
	"github.com/nexxus-io/keel/platform/organizationadmin/internal/application"
	"testing"
)

type hiddenRunner struct{ tx *hiddenTx }

func (r hiddenRunner) Within(_ context.Context, fn func(application.Transaction) error) error {
	return fn(r.tx)
}

type hiddenTx struct{ calls, audits int }

func (*hiddenTx) AuthorizeParent(context.Context, string) error { panic("unexpected create") }
func (*hiddenTx) Create(context.Context, application.Input) (application.Unit, error) {
	panic("unexpected create")
}
func (*hiddenTx) AuditCreate(context.Context, string) error { panic("unexpected create") }
func (*hiddenTx) BeginList(context.Context) error           { return nil }
func (t *hiddenTx) Candidates(_ context.Context, q application.Query) ([]application.Unit, error) {
	t.calls++
	units := make([]application.Unit, q.Limit)
	for i := range units {
		units[i].ID = fmt.Sprintf("%05d-%03d", t.calls, i)
	}
	return units, nil
}
func (*hiddenTx) CanRead(context.Context, string) (bool, error) { return false, nil }
func (*hiddenTx) Actions(context.Context, application.Unit) (bool, bool, bool, error) {
	panic("hidden unit must not receive hints")
}
func (t *hiddenTx) AuditList(context.Context) error { t.audits++; return nil }
func TestListBoundsHiddenCandidateScan(t *testing.T) {
	tx := &hiddenTx{}
	service, err := application.New(hiddenRunner{tx})
	if err != nil {
		t.Fatal(err)
	}
	page, err := service.List(context.Background(), application.Query{Limit: 10})
	if !errors.Is(err, application.ErrQueryTooBroad) || len(page.Units) != 0 || page.NextAfter != "" || tx.calls != 50 || tx.audits != 0 {
		t.Fatalf("bounded scan: calls=%d audits=%d page=%+v err=%v", tx.calls, tx.audits, page, err)
	}
}

func (*hiddenTx) AuthorizeUpdate(context.Context, string) error { panic("unexpected update") }
func (*hiddenTx) LoadUnit(context.Context, string) (application.Unit, error) {
	panic("unexpected update")
}
func (*hiddenTx) AuthorizeMove(context.Context) error { panic("unexpected update") }
func (*hiddenTx) CheckMoveImpact(context.Context, string, string, string) error {
	panic("unexpected update")
}
func (*hiddenTx) ReviseUnit(context.Context, string, application.UpdateInput) (application.Unit, error) {
	panic("unexpected update")
}
func (*hiddenTx) AuditUpdate(context.Context, string, bool) error { panic("unexpected update") }
