package application_test

import (
	"context"
	"errors"
	"fmt"
	"github.com/nexxus-io/keel/platform/accountadmin/internal/application"
	"testing"
)

type hiddenRunner struct{ tx *hiddenTx }

func (r hiddenRunner) WithinList(_ context.Context, fn func(application.ListTransaction) error) error {
	return fn(r.tx)
}

type hiddenTx struct {
	calls  int
	audits int
}

func (*hiddenTx) BeginList(context.Context) error         { return nil }
func (*hiddenTx) CanCreate(context.Context) (bool, error) { return false, nil }
func (t *hiddenTx) Candidates(_ context.Context, q application.AccountQuery) ([]application.AccountSummary, error) {
	t.calls++
	out := make([]application.AccountSummary, q.Limit)
	for i := range out {
		out[i].ID = fmt.Sprintf("%05d-%03d", t.calls, i)
	}
	return out, nil
}
func (*hiddenTx) CanRead(context.Context, string) (bool, error) { return false, nil }
func (*hiddenTx) Actions(context.Context, application.AccountSummary) (bool, bool, bool, bool, bool, error) {
	return false, false, false, false, false, nil
}
func (t *hiddenTx) AuditList(context.Context) error { t.audits++; return nil }
func TestListBoundsHiddenCandidateScan(t *testing.T) {
	tx := &hiddenTx{}
	service, err := application.NewLister(hiddenRunner{tx})
	if err != nil {
		t.Fatal(err)
	}
	page, err := service.List(context.Background(), application.AccountQuery{Limit: 10})
	if !errors.Is(err, application.ErrQueryTooBroad) || len(page.Accounts) != 0 || page.NextAfter != "" || tx.calls != 50 || tx.audits != 0 {
		t.Fatalf("bounded scan failed: calls=%d audits=%d page=%+v err=%v", tx.calls, tx.audits, page, err)
	}
}
