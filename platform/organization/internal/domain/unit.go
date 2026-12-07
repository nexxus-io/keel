// Package domain contains organization invariants independent of transport and storage.
package domain

import (
	"errors"
	"math"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	ErrInvalid   = errors.New("invalid organization")
	ErrVersion   = errors.New("organization version conflict")
	ErrRoot      = errors.New("root organization is protected")
	ErrNotFound  = errors.New("organization not found or archived")
	ErrCycle     = errors.New("organization cycle")
	ErrDuplicate = errors.New("organization name already exists under parent")
)

var uuid = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type Kind string

const (
	Company    Kind = "company"
	Department Kind = "department"
	Team       Kind = "team"
)

// Unit is immutable to callers. Parent is an empty string only for the root.
type Unit struct {
	id, parent, name, description string
	kind                          Kind
	version                       int64
}

func New(id, parent, name string, kind Kind, description string) (Unit, error) {
	if parent == "" {
		return Unit{}, ErrInvalid
	}
	return restore(id, parent, name, kind, description, 1)
}

// Restore validates persisted state; only infrastructure should restore the root.
func Restore(id, parent, name string, kind Kind, description string, version int64) (Unit, error) {
	return restore(id, parent, name, kind, description, version)
}

func restore(id, parent, name string, kind Kind, description string, version int64) (Unit, error) {
	name = strings.TrimSpace(name)
	if !uuid.MatchString(id) || (parent != "" && (!uuid.MatchString(parent) || parent == id)) ||
		!utf8.ValidString(name) || name == "" || strings.ContainsRune(name, '\x00') || utf8.RuneCountInString(name) > 120 ||
		!utf8.ValidString(description) || strings.ContainsRune(description, '\x00') || utf8.RuneCountInString(description) > 500 || version < 1 {
		return Unit{}, ErrInvalid
	}
	if kind != Company && kind != Department && kind != Team {
		return Unit{}, ErrInvalid
	}
	if parent == "" && kind != Company {
		return Unit{}, ErrInvalid
	}
	return Unit{id: id, parent: parent, name: name, kind: kind, description: description, version: version}, nil
}

func (u Unit) ID() string          { return u.id }
func (u Unit) Parent() string      { return u.parent }
func (u Unit) Name() string        { return u.name }
func (u Unit) Kind() Kind          { return u.kind }
func (u Unit) Description() string { return u.description }
func (u Unit) Version() int64      { return u.version }
func (u Unit) IsRoot() bool        { return u.parent == "" }

// Revise checks aggregate rules. The application/storage transaction must
// validate parent existence, authorization and cycles before committing.
func (u Unit) Revise(expected int64, parent, name string, kind Kind, description string) (Unit, error) {
	if expected != u.version || u.version == math.MaxInt64 {
		return Unit{}, ErrVersion
	}
	if (u.IsRoot() && (parent != "" || kind != Company)) || (!u.IsRoot() && parent == "") {
		return Unit{}, ErrRoot
	}
	return restore(u.id, parent, name, kind, description, u.version+1)
}
