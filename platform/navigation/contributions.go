package navigation

import (
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nexxus-io/keel/foundation/module"
	"github.com/nexxus-io/keel/platform/authorization"
	"github.com/nexxus-io/keel/platform/identity"
)

// NewFromModules discovers optional declarations only among modules explicitly
// passed by the composition root. Each owner becomes a required dependency.
func NewFromModules(pool *pgxpool.Pool, ids *identity.Runtime, auth *authorization.Module, enabled []module.Module) (*Module, error) {
	contributions := []Contribution{}
	for _, m := range enabled {
		if m == nil {
			return nil, errors.New("nil module")
		}
		if c, ok := m.(module.NavigationContributor); ok {
			entries, err := convertContribution(c.NavigationEntries(), 1, new(int))
			if err != nil {
				return nil, err
			}
			if len(entries) > 0 {
				contributions = append(contributions, Contribution{Owner: m.Name(), Entries: entries})
			}
		}
	}
	return New(pool, ids, auth, enabled, contributions)
}
func convertContribution(entries []module.NavigationEntry, depth int, count *int) ([]Entry, error) {
	if depth > 8 && len(entries) > 0 {
		return nil, ErrInvalidCatalogue
	}
	result := make([]Entry, 0, len(entries))
	for _, e := range entries {
		*count = *count + 1
		if *count > 1000 {
			return nil, ErrInvalidCatalogue
		}
		children, err := convertContribution(e.Children, depth+1, count)
		if err != nil {
			return nil, err
		}
		result = append(result, Entry{ID: e.ID, Title: e.Title, Icon: e.Icon, Path: e.Path, Permission: e.Permission, Order: e.Order, Children: children})
	}
	return result, nil
}
