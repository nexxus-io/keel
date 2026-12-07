// Package domain validates immutable navigation contributions from enabled modules.
package domain

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

var ErrInvalid = errors.New("invalid navigation catalogue")
var identifier = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
var route = regexp.MustCompile(`^/[a-zA-Z0-9_-]+(/[a-zA-Z0-9_-]+)*$`)
var icon = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

type Entry struct {
	ID, Title, Icon, Path, Permission string
	Owner                             string
	Hidden                            bool
	UsingDefault                      bool
	Version                           int64
	Order                             int
	Children                          []Entry
}
type Contribution struct {
	Owner   string
	Entries []Entry
}
type Catalogue struct {
	entries []Entry
	owners  []string
}

// New copies all input; callers cannot alter a catalogue after validation.
// Group entries have children and no path/permission; pages have a local path
// and one permission. Identifiers and paths are unique across all owners.
func New(contributions []Contribution, enabled map[string]bool, validPermission func(string) error) (*Catalogue, error) {
	if validPermission == nil {
		return nil, ErrInvalid
	}
	ids, paths, owners := map[string]bool{}, map[string]bool{}, map[string]bool{}
	count := 0
	var walk func([]Entry, int, string) ([]Entry, error)
	walk = func(entries []Entry, depth int, owner string) ([]Entry, error) {
		if depth > 8 {
			return nil, ErrInvalid
		}
		out := make([]Entry, 0, len(entries))
		for _, e := range entries {
			count++
			if count > 1000 || !identifier.MatchString(e.ID) || ids[e.ID] || !utf8.ValidString(e.Title) || strings.TrimSpace(e.Title) != e.Title || e.Title == "" || len(e.Title) > 240 || strings.ContainsAny(e.Title, "\x00\r\n") || (e.Icon != "" && !icon.MatchString(e.Icon)) || e.Order < -100000 || e.Order > 100000 {
				return nil, fmt.Errorf("%w: invalid entry", ErrInvalid)
			}
			ids[e.ID] = true
			e.Owner = owner
			e.Hidden = false
			e.UsingDefault = true
			e.Version = 0
			if len(e.Children) > 0 {
				if e.Path != "" || e.Permission != "" {
					return nil, fmt.Errorf("%w: invalid group", ErrInvalid)
				}
				children, err := walk(e.Children, depth+1, owner)
				if err != nil {
					return nil, err
				}
				e.Children = children
			} else {
				if !route.MatchString(e.Path) || paths[e.Path] || e.Permission == "" {
					return nil, fmt.Errorf("%w: invalid page", ErrInvalid)
				}
				if err := validPermission(e.Permission); err != nil {
					return nil, fmt.Errorf("%w: page %s: %v", ErrInvalid, e.ID, err)
				}
				paths[e.Path] = true
				e.Children = nil
			}
			out = append(out, e)
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].Order != out[j].Order {
				return out[i].Order < out[j].Order
			}
			return out[i].ID < out[j].ID
		})
		return out, nil
	}
	entries := []Entry{}
	for _, c := range contributions {
		if !identifier.MatchString(c.Owner) || !enabled[c.Owner] || owners[c.Owner] || len(c.Entries) == 0 {
			return nil, fmt.Errorf("%w: invalid or disabled owner", ErrInvalid)
		}
		owners[c.Owner] = true
		batch, err := walk(c.Entries, 1, c.Owner)
		if err != nil {
			return nil, err
		}
		entries = append(entries, batch...)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Order != entries[j].Order {
			return entries[i].Order < entries[j].Order
		}
		return entries[i].ID < entries[j].ID
	})
	names := make([]string, 0, len(owners))
	for owner := range owners {
		names = append(names, owner)
	}
	sort.Strings(names)
	return &Catalogue{entries: entries, owners: names}, nil
}
func clone(entries []Entry) []Entry {
	out := make([]Entry, len(entries))
	for i, e := range entries {
		e.Children = clone(e.Children)
		out[i] = e
	}
	return out
}
func (c *Catalogue) Entries() []Entry { return clone(c.entries) }
func (c *Catalogue) Owners() []string { return append([]string(nil), c.owners...) }
