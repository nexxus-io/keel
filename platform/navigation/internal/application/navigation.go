// Package application filters navigation without performing resource authorization.
package application

import (
	"context"
	"errors"
	"github.com/nexxus-io/keel/platform/navigation/internal/domain"
)

type Transaction interface {
	Begin(context.Context) error
	CanShow(context.Context, string) (bool, error)
	Audit(context.Context) error
	BeginManage(context.Context) error
	Load(context.Context, []domain.Key) (map[string]domain.Override, error)
	Save(context.Context, domain.Override, int64) error
	AuditManage(context.Context, string) error
	AuditReset(context.Context, string) error
}
type Runner interface {
	Within(context.Context, func(Transaction) error) error
}
type Service struct {
	runner    Runner
	catalogue *domain.Catalogue
}

func New(r Runner, c *domain.Catalogue) (*Service, error) {
	if r == nil || c == nil {
		return nil, errors.New("navigation dependencies required")
	}
	return &Service{r, c}, nil
}
func (s *Service) List(ctx context.Context) ([]domain.Entry, error) {
	result := []domain.Entry{}
	err := s.runner.Within(ctx, func(tx Transaction) error {
		if err := tx.Begin(ctx); err != nil {
			return err
		}
		overrides, err := tx.Load(ctx, s.catalogue.Keys())
		if err != nil {
			return err
		}
		entries := domain.ApplyOverrides(s.catalogue.Entries(), overrides)
		var filter func([]domain.Entry) ([]domain.Entry, error)
		filter = func(entries []domain.Entry) ([]domain.Entry, error) {
			out := []domain.Entry{}
			for _, entry := range entries {
				if entry.Hidden {
					continue
				}
				if len(entry.Children) > 0 {
					children, err := filter(entry.Children)
					if err != nil {
						return nil, err
					}
					if len(children) == 0 {
						continue
					}
					entry.Children = children
				} else {
					ok, err := tx.CanShow(ctx, entry.Permission)
					if err != nil {
						return nil, err
					}
					if !ok {
						continue
					}
				}
				out = append(out, entry)
			}
			return out, nil
		}
		result, err = filter(entries)
		if err != nil {
			return err
		}
		return tx.Audit(ctx)
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

type Change struct {
	Title, Icon string
	Order       int
	Hidden      bool
	Version     int64
}
type ChangeResult struct {
	Entry   domain.Entry
	Changed bool
}

func (s *Service) ManageList(ctx context.Context) ([]domain.Entry, error) {
	var result []domain.Entry
	err := s.runner.Within(ctx, func(tx Transaction) error {
		if err := tx.BeginManage(ctx); err != nil {
			return err
		}
		overrides, err := tx.Load(ctx, s.catalogue.Keys())
		if err != nil {
			return err
		}
		result = domain.ApplyOverrides(s.catalogue.Entries(), overrides)
		return tx.AuditManage(ctx, "all")
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
func (s *Service) Change(ctx context.Context, id string, in Change) (ChangeResult, error) {
	var result ChangeResult
	err := s.runner.Within(ctx, func(tx Transaction) error {
		if err := tx.BeginManage(ctx); err != nil {
			return err
		}
		entry, ok := s.catalogue.Find(id)
		if !ok {
			return domain.ErrNotFound
		}
		candidate := domain.Override{Owner: entry.Owner, ID: entry.ID, Title: in.Title, Icon: in.Icon, Order: in.Order, Hidden: in.Hidden, Version: in.Version}
		if err := candidate.Validate(); err != nil {
			return err
		}
		overrides, err := tx.Load(ctx, []domain.Key{{Owner: entry.Owner, ID: entry.ID}})
		if err != nil {
			return err
		}
		if current, exists := overrides[id]; exists {
			entry = domain.ApplyOverrides([]domain.Entry{entry}, map[string]domain.Override{id: current})[0]
		}
		if entry.Version != in.Version {
			return domain.ErrVersion
		}
		changed := entry.Title != in.Title || entry.Icon != in.Icon || entry.Order != in.Order || entry.Hidden != in.Hidden
		if changed {
			if in.Version == int64(^uint64(0)>>1) {
				return domain.ErrVersion
			}
			candidate.Version = in.Version + 1
			if err := tx.Save(ctx, candidate, in.Version); err != nil {
				return err
			}
			entry.Title = in.Title
			entry.Icon = in.Icon
			entry.Order = in.Order
			entry.Hidden = in.Hidden
			entry.UsingDefault = false
			entry.Version = candidate.Version
		}
		result = ChangeResult{Entry: entry, Changed: changed}
		return tx.AuditManage(ctx, id)
	})
	if err != nil {
		return ChangeResult{}, err
	}
	return result, nil
}

// Reset keeps a versioned record so a stale version-zero edit cannot overwrite
// a reset (the ABA problem), and future catalogue defaults remain authoritative.
func (s *Service) Reset(ctx context.Context, id string, expected int64) (ChangeResult, error) {
	if expected < 0 {
		return ChangeResult{}, domain.ErrInvalidOverride
	}
	var result ChangeResult
	err := s.runner.Within(ctx, func(tx Transaction) error {
		if err := tx.BeginManage(ctx); err != nil {
			return err
		}
		entry, ok := s.catalogue.Find(id)
		if !ok {
			return domain.ErrNotFound
		}
		overrides, err := tx.Load(ctx, []domain.Key{{Owner: entry.Owner, ID: entry.ID}})
		if err != nil {
			return err
		}
		current, exists := overrides[id]
		if exists {
			entry.Version = current.Version
		}
		if entry.Version != expected {
			return domain.ErrVersion
		}
		changed := exists && !current.UseDefault
		if changed {
			if expected == int64(^uint64(0)>>1) {
				return domain.ErrVersion
			}
			o := domain.Override{Owner: entry.Owner, ID: entry.ID, Title: entry.Title, Icon: entry.Icon, Order: entry.Order, Hidden: entry.Hidden, UseDefault: true, Version: expected + 1}
			if err := tx.Save(ctx, o, expected); err != nil {
				return err
			}
			entry.Version = o.Version
		}
		entry.UsingDefault = true
		result = ChangeResult{Entry: entry, Changed: changed}
		return tx.AuditReset(ctx, id)
	})
	if err != nil {
		return ChangeResult{}, err
	}
	return result, nil
}
