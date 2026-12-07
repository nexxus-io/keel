package postgres

import (
	"context"
	"errors"
)

// Hierarchy is tied to a caller-owned transaction and holds the tree lock.
type Hierarchy struct{ tx treeExecutor }

func NewHierarchy(ctx context.Context, tx treeExecutor) (*Hierarchy, error) {
	if tx == nil {
		return nil, errors.New("organization transaction is required")
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, TreeLockID); err != nil {
		return nil, err
	}
	return &Hierarchy{tx: tx}, nil
}

func (h *Hierarchy) Active(ctx context.Context, id string) (bool, error) {
	var exists bool
	// Treat a node with an archived/missing ancestor or an ancestor cycle as
	// inactive even if corrupted/manual data says the node itself is active.
	err := h.tx.QueryRow(ctx, `WITH RECURSIVE chain AS (
		SELECT id,parent_id,archived FROM organization.units WHERE id=$1
		UNION SELECT u.id,u.parent_id,u.archived FROM organization.units u JOIN chain c ON u.id=c.parent_id
	) SELECT EXISTS(SELECT FROM chain WHERE id=$1 AND NOT archived)
		AND NOT EXISTS(SELECT FROM chain WHERE archived)
		AND EXISTS(SELECT FROM chain WHERE parent_id IS NULL)`, id).Scan(&exists)
	return exists, err
}

// Descendant follows only active nodes. UNION terminates even if imported
// data contains an unexpected cycle. A node is not its own descendant.
func (h *Hierarchy) Descendant(ctx context.Context, ancestor, id string) (bool, error) {
	var exists bool
	err := h.tx.QueryRow(ctx, `WITH RECURSIVE tree AS (
		SELECT id FROM organization.units WHERE id=$1 AND NOT archived
		UNION SELECT u.id FROM organization.units u JOIN tree t ON u.parent_id=t.id WHERE NOT u.archived
	) SELECT $1::uuid<>$2::uuid AND EXISTS(SELECT FROM tree WHERE id=$2)`, ancestor, id).Scan(&exists)
	return exists, err
}

// ActiveScope enumerates active organization IDs under the hierarchy lock.
// The finite bound prevents unbounded allocations and fails closed; callers
// must not treat a partial set as complete.
func (h *Hierarchy) ActiveScope(ctx context.Context, all bool, exact, subtrees []string) ([]string, []string, error) {
	const maxOrganizations = 100000
	rows, err := h.tx.Query(ctx, `WITH RECURSIVE active(id) AS (
 SELECT id FROM organization.units WHERE parent_id IS NULL AND NOT archived
 UNION SELECT u.id FROM organization.units u JOIN active a ON u.parent_id=a.id WHERE NOT u.archived
), descendants(id) AS (
 SELECT id FROM active WHERE id = ANY(ARRAY(SELECT v::uuid FROM unnest($2::text[]) v))
 UNION SELECT u.id FROM organization.units u JOIN descendants d ON u.parent_id=d.id JOIN active a ON a.id=u.id
)
SELECT a.id::text, ($3::boolean OR a.id=ANY(ARRAY(SELECT v::uuid FROM unnest($1::text[]) v)) OR EXISTS(SELECT 1 FROM descendants d WHERE d.id=a.id)) FROM active a LIMIT $4`, exact, subtrees, all, maxOrganizations+1)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	active, allowed := []string{}, []string{}
	for rows.Next() {
		var id string
		var permitted bool
		if err := rows.Scan(&id, &permitted); err != nil {
			return nil, nil, err
		}
		active = append(active, id)
		if len(active) > maxOrganizations {
			return nil, nil, errors.New("organization scope exceeds safety limit")
		}
		if permitted {
			allowed = append(allowed, id)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	return active, allowed, nil
}
