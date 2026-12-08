// A resource participant commits one business PostgreSQL transaction together
// with Keel authorization and audit. Keel is the durable decision maker.
package authorization

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nexxus-io/keel/platform/identity"
)

type ResourceParticipant struct {
	module *Module
	pool   *pgxpool.Pool
	name   string
}

var participantName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)
var transactionUUID = regexp.MustCompile(`^[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12}$`)

func (m *Module) BindResourceDatabase(name string, pool *pgxpool.Pool) (*ResourceParticipant, error) {
	if m == nil || m.roles == nil || pool == nil || m.roles.pool == pool || !participantName.MatchString(name) {
		return nil, errors.New("separate business database and participant name required")
	}
	return &ResourceParticipant{m, pool, name}, nil
}

// The business migration owns two technical tables in its schema. The stable
// database UUID prevents recovery from using a replacement database by mistake.
func (p *ResourceParticipant) table(name string) string {
	return pgx.Identifier{p.name, name}.Sanitize()
}
func (p *ResourceParticipant) databaseID(ctx context.Context, c *pgx.Conn) (string, error) {
	var id string
	var capacity int
	var durable bool
	err := c.QueryRow(ctx, "SELECT id::text,current_setting('max_prepared_transactions')::int,current_setting('synchronous_commit')<>'off' FROM "+p.table("transaction_participant")+" WHERE singleton").Scan(&id, &capacity, &durable)
	if err != nil {
		return "", err
	}
	if !durable {
		return "", errors.New("business database requires synchronous commit")
	}
	if capacity < 1 {
		return "", errors.New("business database requires max_prepared_transactions > 0")
	}
	return id, nil
}
func (p *ResourceParticipant) Check(ctx context.Context) error {
	b, err := p.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer b.Release()
	_, err = p.databaseID(ctx, b.Conn())
	return err
}

// Hold a business *session* lock, including across PREPARE, on the exact
// connection that issues PREPARE. Recovery cannot overtake a delayed worker.
func withParticipantLock(ctx context.Context, b *pgx.Conn, id string, fn func() error) (bool, error) {
	var locked bool
	err := b.QueryRow(ctx, "SELECT pg_try_advisory_lock(hashtextextended($1,0))", "keel-resource:"+id).Scan(&locked)
	if err != nil {
		// The server may have acquired the session lock before a response was lost.
		_ = b.Close(context.Background())
		return false, err
	}
	if !locked {
		return false, nil
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		var released bool
		if err := b.QueryRow(cleanup, "SELECT pg_advisory_unlock(hashtextextended($1,0))", "keel-resource:"+id).Scan(&released); err != nil || !released {
			_ = b.Close(cleanup)
		}
	}()
	return true, fn()
}

func (p *ResourceParticipant) WithinResourceWrite(ctx context.Context, principal identity.Principal, fn func(SQLTransaction, *Decision) error) error {
	if fn == nil {
		return errors.New("business callback required")
	}
	if err := p.module.Ready(ctx); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	id := fmt.Sprintf("%x-%x-%x-%x-%x", nonce[:4], nonce[4:6], nonce[6:8], nonce[8:10], nonce[10:])
	business, err := p.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer business.Release()
	system, err := p.module.roles.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer system.Release()
	b, s := business.Conn(), system.Conn()
	locked, err := withParticipantLock(ctx, b, id, func() error {
		dbID, err := p.databaseID(ctx, b)
		if err != nil {
			return err
		}
		if err = pgx.BeginFunc(ctx, s, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SET LOCAL synchronous_commit=on"); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO "authorization".resource_transactions(id,participant,participant_id) VALUES($1,$2,$3)`, id, p.name, dbID)
			return err
		}); err != nil {
			return err
		}
		err = pgx.BeginFunc(ctx, s, func(st pgx.Tx) error {
			// The row lock orders recovery against a system COMMIT with an unknown result.
			var decision string
			if err := st.QueryRow(ctx, `SELECT decision FROM "authorization".resource_transactions WHERE id=$1 FOR UPDATE`, id).Scan(&decision); err != nil {
				return err
			}
			if decision != "pending" {
				return errors.New("transaction already decided")
			}
			if _, err := st.Exec(ctx, "SET LOCAL synchronous_commit=on"); err != nil {
				return err
			}
			bt, err := b.Begin(ctx)
			if err != nil {
				return err
			}
			defer func() {
				if b.PgConn().TxStatus() != 'I' {
					cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
					defer cancel()
					_ = bt.Rollback(cleanup)
				}
			}()
			if _, err = bt.Exec(ctx, "SET LOCAL synchronous_commit=on"); err != nil {
				return err
			}
			err = p.module.withinResourceTransaction(ctx, st, principal, func(_ SQLTransaction, d *Decision) error {
				if err := fn(&sqlView{tx: bt}, d); err != nil {
					return err
				}
				if _, err := bt.Exec(ctx, "INSERT INTO "+p.table("transaction_receipts")+"(id) VALUES($1)", id); err != nil {
					return err
				}
				_, err := bt.Exec(ctx, "PREPARE TRANSACTION 'keel_"+id+"'")
				return err
			}, nil)
			if err != nil {
				return err
			}
			_, err = st.Exec(ctx, `UPDATE "authorization".resource_transactions SET decision='commit' WHERE id=$1`, id)
			return err
		})
		// Even if COMMIT's response was lost, consult the durable decision through a
		// fresh transaction. A disconnected session leaves the entry for recovery.
		committed, finishErr := p.finish(ctx, s, b, id, dbID)
		if finishErr != nil {
			return fmt.Errorf("resource transaction %s requires recovery: %w", id, finishErr)
		}
		if committed {
			return nil
		}
		if err != nil {
			return err
		}
		return errors.New("resource transaction aborted")
	})
	if !locked && err == nil {
		return errors.New("resource transaction is busy")
	}
	return err
}

func (p *ResourceParticipant) finish(ctx context.Context, s, b *pgx.Conn, id, dbID string) (bool, error) {
	if !transactionUUID.MatchString(id) {
		return false, errors.New("invalid resource transaction ID")
	}
	committed := false
	err := pgx.BeginFunc(ctx, s, func(tx pgx.Tx) error {
		var decision, registered string
		err := tx.QueryRow(ctx, `SELECT decision,participant_id::text FROM "authorization".resource_transactions WHERE id=$1 AND participant=$2 FOR UPDATE`, id, p.name).Scan(&decision, &registered)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if registered != dbID {
			return errors.New("resource transaction database identity mismatch")
		}
		var prepared bool
		if err = b.QueryRow(ctx, "SELECT EXISTS(SELECT FROM pg_prepared_xacts WHERE gid=$1 AND database=current_database())", "keel_"+id).Scan(&prepared); err != nil {
			return err
		}
		committed = decision == "commit"
		if prepared {
			command := "ROLLBACK PREPARED"
			if committed {
				command = "COMMIT PREPARED"
			}
			if _, err = b.Exec(ctx, command+" 'keel_"+id+"'"); err != nil {
				return err
			}
		}
		var receipt bool
		if err = b.QueryRow(ctx, "SELECT EXISTS(SELECT FROM "+p.table("transaction_receipts")+" WHERE id=$1)", id).Scan(&receipt); err != nil {
			return err
		}
		if receipt != committed {
			return errors.New("participant receipt disagrees with durable decision")
		}
		_, err = tx.Exec(ctx, `DELETE FROM "authorization".resource_transactions WHERE id=$1`, id)
		return err
	})
	return committed, err
}

// Recover uses independent connections. Request-pool exhaustion (for example
// while waiting on a prepared row) must not prevent recovery from releasing it.
func (p *ResourceParticipant) Recover(ctx context.Context) error {
	s, err := pgx.ConnectConfig(ctx, p.module.roles.pool.Config().ConnConfig)
	if err != nil {
		return err
	}
	defer s.Close(context.Background())
	b, err := pgx.ConnectConfig(ctx, p.pool.Config().ConnConfig)
	if err != nil {
		return err
	}
	defer b.Close(context.Background())
	dbID, err := p.databaseID(ctx, b)
	if err != nil {
		return err
	}
	rows, err := s.Query(ctx, `SELECT id::text FROM "authorization".resource_transactions WHERE participant=$1 ORDER BY created_at`, p.name)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	var failures error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return errors.Join(failures, err)
		}
		_, err := withParticipantLock(ctx, b, id, func() error { _, err := p.finish(ctx, s, b, id, dbID); return err })
		if err != nil {
			failures = errors.Join(failures, fmt.Errorf("recover resource transaction %s: %w", id, err))
		}
	}
	return failures
}
