package domain

import (
	"errors"
	"sort"
	"strings"
	"unicode/utf8"
)

var ErrInvalidOverride = errors.New("invalid navigation override")
var ErrInvalidState = errors.New("invalid stored navigation override")
var ErrVersion = errors.New("navigation version conflict")
var ErrNotFound = errors.New("navigation entry not found")

type Key struct{ Owner, ID string }
type Override struct {
	Owner, ID, Title, Icon string
	Order                  int
	Hidden                 bool
	UseDefault             bool
	Version                int64
}

func (o Override) Validate() error {
	if !identifier.MatchString(o.Owner) || !identifier.MatchString(o.ID) || !utf8.ValidString(o.Title) || strings.TrimSpace(o.Title) != o.Title || o.Title == "" || len(o.Title) > 240 || strings.ContainsAny(o.Title, "\x00\r\n") || (o.Icon != "" && !icon.MatchString(o.Icon)) || o.Order < -100000 || o.Order > 100000 || o.Version < 0 {
		return ErrInvalidOverride
	}
	return nil
}
func (o Override) ValidateStored() error {
	if err := o.Validate(); err != nil || o.Version < 1 {
		return ErrInvalidState
	}
	return nil
}
func (c *Catalogue) Keys() []Key {
	var out []Key
	var walk func([]Entry)
	walk = func(es []Entry) {
		for _, e := range es {
			out = append(out, Key{Owner: e.Owner, ID: e.ID})
			walk(e.Children)
		}
	}
	walk(c.entries)
	return out
}
func (c *Catalogue) Find(id string) (Entry, bool) {
	var result Entry
	found := false
	var walk func([]Entry)
	walk = func(es []Entry) {
		for _, e := range es {
			if e.ID == id {
				result = e
				found = true
				return
			}
			walk(e.Children)
			if found {
				return
			}
		}
	}
	walk(c.Entries())
	return result, found
}
func ApplyOverrides(entries []Entry, overrides map[string]Override) []Entry {
	for i := range entries {
		e := &entries[i]
		if o, ok := overrides[e.ID]; ok && o.Owner == e.Owner {
			if !o.UseDefault {
				e.Title = o.Title
				e.Icon = o.Icon
				e.Order = o.Order
				e.Hidden = o.Hidden
			}
			e.UsingDefault = o.UseDefault
			e.Version = o.Version
		}
		e.Children = ApplyOverrides(e.Children, overrides)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Order != entries[j].Order {
			return entries[i].Order < entries[j].Order
		}
		return entries[i].ID < entries[j].ID
	})
	return entries
}
