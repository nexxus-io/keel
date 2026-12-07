package postgres

import (
	"context"
	"github.com/nexxus-io/keel/platform/organization/internal/domain"
)

func (t *TreeTx) List(ctx context.Context, q domain.Query) ([]domain.Unit, error) {
	q, err := domain.NormalizeQuery(q)
	if err != nil {
		return nil, err
	}
	rows, err := t.tx.Query(ctx, `SELECT id::text,COALESCE(parent_id::text,''),name,kind,description,version FROM organization.units WHERE NOT archived AND (NULLIF($2::text,'') IS NULL OR id>NULLIF($2::text,'')::uuid) AND strpos(lower(name),lower($1))>0 ORDER BY id LIMIT $3`, q.Search, q.After, q.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.Unit{}
	for rows.Next() {
		var id, parent, name, kind, description string
		var version int64
		if err := rows.Scan(&id, &parent, &name, &kind, &description, &version); err != nil {
			return nil, err
		}
		unit, err := domain.Restore(id, parent, name, domain.Kind(kind), description, version)
		if err != nil {
			return nil, err
		}
		result = append(result, unit)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
