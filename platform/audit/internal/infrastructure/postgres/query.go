package postgres

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/nexxus-io/keel/platform/audit/internal/domain"
	"time"
)

type QueryExecutor interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}
type Entry struct {
	ID                                    int64
	ActorID, Action, TargetKind, TargetID string
	OccurredAt                            time.Time
}

func List(ctx context.Context, tx QueryExecutor, q domain.Query) ([]Entry, error) {
	if err := domain.ValidateQuery(q); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT id,actor_id::text,action,target_kind,target_id,occurred_at FROM audit.events
 WHERE ($1::bigint=0 OR id<$1) AND ($2::text='' OR actor_id=NULLIF($2,'')::uuid)
 AND ($3::text='' OR action=$3) AND ($4::timestamptz IS NULL OR occurred_at >= $4)
 AND ($5::timestamptz IS NULL OR occurred_at < $5) ORDER BY id DESC LIMIT $6`, q.Before, q.ActorID, q.Action, q.Since, q.Until, q.Limit+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Entry{}
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.ActorID, &e.Action, &e.TargetKind, &e.TargetID, &e.OccurredAt); err != nil {
			return nil, err
		}
		result = append(result, e)
	}
	return result, rows.Err()
}
