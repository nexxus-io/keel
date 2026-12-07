package domain

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

var ErrInvalidAccountQuery = errors.New("invalid account query")
var accountUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type AccountQuery struct {
	Search, After string
	Limit         int
}
type AccountSummary struct {
	ID, Login, DisplayName, Email, Phone    string
	Enabled, SuperAdmin, MustChangePassword bool
	Version, ProfileVersion                 int64
}

func NormalizeAccountQuery(q AccountQuery) (AccountQuery, error) {
	if !utf8.ValidString(q.Search) || len(q.Search) > 254 || strings.ContainsRune(q.Search, '\x00') || q.Limit < 1 || q.Limit > 100 || (q.After != "" && !accountUUID.MatchString(q.After)) {
		return AccountQuery{}, ErrInvalidAccountQuery
	}
	q.Search = strings.TrimSpace(q.Search)
	return q, nil
}
