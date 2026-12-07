// Package domain defines the minimal audit event without framework dependencies.
package domain

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

var ErrInvalid = errors.New("invalid audit event")
var uuid = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var action = regexp.MustCompile(`^[a-z][a-z0-9_-]*(\.[a-z][a-z0-9_-]*)+$`)
var targetKind = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

// Event represents a successful operation. Other outcomes and any sensitive
// details require separate design; this type cannot carry arbitrary payloads.
type Event struct{ actor, action, targetKind, targetID string }

func Success(actor, actionCode, kind, id string) (Event, error) {
	if !uuid.MatchString(actor) || len(actionCode) > 128 || !action.MatchString(actionCode) ||
		len(kind) > 64 || !targetKind.MatchString(kind) || !utf8.ValidString(id) ||
		id == "" || strings.TrimSpace(id) != id || len(id) > 200 || strings.ContainsAny(id, "\r\n\x00") {
		return Event{}, ErrInvalid
	}
	return Event{actor: actor, action: actionCode, targetKind: kind, targetID: id}, nil
}

func (e Event) Actor() string      { return e.actor }
func (e Event) Action() string     { return e.action }
func (e Event) TargetKind() string { return e.targetKind }
func (e Event) TargetID() string   { return e.targetID }
func (e Event) Valid() bool {
	_, err := Success(e.actor, e.action, e.targetKind, e.targetID)
	return err == nil
}
