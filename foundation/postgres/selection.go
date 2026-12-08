package postgres

import (
	"errors"
	"fmt"
	"sort"
)

// Select returns the configured pools required by enabled modules. A single
// shared name is initialized once. Unselected definitions are never connected;
// all names must still be unique and well formed. Open validates selected DSNs.
func Select(configured []Config, required ...string) ([]Config, error) {
	byName := make(map[string]Config, len(configured))
	for _, c := range configured {
		if !validName.MatchString(c.Name) {
			return nil, errors.New("invalid PostgreSQL source name")
		}
		if _, ok := byName[c.Name]; ok {
			return nil, fmt.Errorf("duplicate PostgreSQL source %q", c.Name)
		}
		byName[c.Name] = c
	}
	seen := map[string]bool{}
	selected := make([]Config, 0, len(required))
	for _, name := range required {
		if !validName.MatchString(name) {
			return nil, errors.New("invalid required PostgreSQL source name")
		}
		if seen[name] {
			continue
		}
		c, ok := byName[name]
		if !ok {
			return nil, fmt.Errorf("required PostgreSQL source %q not configured", name)
		}
		seen[name] = true
		selected = append(selected, c)
	}
	sort.Slice(selected, func(i, j int) bool { return selected[i].Name < selected[j].Name })
	return selected, nil
}
