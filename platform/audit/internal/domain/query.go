package domain

import (
	"errors"
	"time"
)

var ErrInvalidQuery = errors.New("invalid audit query")

type Query struct {
	ActorID, Action string
	Before          int64
	Since, Until    *time.Time
	Limit           int
}

func ValidateQuery(q Query) error {
	if q.Limit < 1 || q.Limit > 100 || q.Before < 0 || (q.ActorID != "" && !uuid.MatchString(q.ActorID)) || (q.Action != "" && (len(q.Action) > 128 || !action.MatchString(q.Action))) {
		return ErrInvalidQuery
	}
	if q.Since != nil && q.Since.IsZero() || q.Until != nil && q.Until.IsZero() || q.Since != nil && q.Until != nil && !q.Since.Before(*q.Until) {
		return ErrInvalidQuery
	}
	return nil
}
