package domain

import (
	"errors"
	"strings"
	"unicode/utf8"
)

var ErrInvalidQuery = errors.New("invalid organization query")

type Query struct {
	Search, After string
	Limit         int
}

func NormalizeQuery(q Query) (Query, error) {
	if !utf8.ValidString(q.Search) || strings.ContainsRune(q.Search, '\x00') || utf8.RuneCountInString(q.Search) > 120 || q.Limit < 1 || q.Limit > 100 || (q.After != "" && !uuid.MatchString(q.After)) {
		return Query{}, ErrInvalidQuery
	}
	q.Search = strings.TrimSpace(q.Search)
	return q, nil
}
