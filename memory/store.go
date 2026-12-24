// Package memory provides a thread-safe in-memory fx.Store for tests and local development.
package memory

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.ralva.dev/lib/errkind"

	"go.ralva.dev/fx"
)

type obsKey struct {
	sourceID uuid.UUID
	date     fx.CalendarDate
}

// Store is an in-memory fx.Store.
type Store struct {
	sourcesByID   map[uuid.UUID]fx.RateSource
	sourcesByCode map[string]uuid.UUID
	observations  map[obsKey]fx.RateObservation
	mu            sync.RWMutex
}

// New returns an empty in-memory Store.
func New() *Store {
	return &Store{
		sourcesByID:   make(map[uuid.UUID]fx.RateSource),
		sourcesByCode: make(map[string]uuid.UUID),
		observations:  make(map[obsKey]fx.RateObservation),
	}
}

// NewWithDefaults returns an in-memory Store pre-seeded with fx.DefaultSources().
func NewWithDefaults() *Store {
	s := New()
	for _, src := range fx.DefaultSources() {
		_, _ = s.CreateSource(context.Background(), src)
	}
	return s
}

// ListSources returns configured sources ordered by code.
func (s *Store) ListSources(_ context.Context, activeOnly bool) ([]fx.RateSource, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]fx.RateSource, 0, len(s.sourcesByID))
	for _, src := range s.sourcesByID {
		if activeOnly && !src.Active {
			continue
		}
		out = append(out, src)
	}
	slices.SortFunc(out, func(a, b fx.RateSource) int {
		return cmp.Compare(a.Code, b.Code)
	})
	return out, nil
}

// GetSourceByCode returns the source with the given code.
func (s *Store) GetSourceByCode(_ context.Context, code string) (fx.RateSource, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	id, ok := s.sourcesByCode[code]
	if !ok {
		return fx.RateSource{}, errkind.New(errkind.KindNotFound, fx.ErrSourceNotFound)
	}
	return s.sourcesByID[id], nil
}

// CreateSource inserts a new rate source.
func (s *Store) CreateSource(_ context.Context, params fx.CreateSourceParams) (fx.RateSource, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.sourcesByCode[params.Code]; exists {
		return fx.RateSource{}, errkind.New(errkind.KindConflict, fx.ErrSourceExists)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return fx.RateSource{}, fmt.Errorf("fx memory: generate source id: %w", err)
	}
	now := time.Now().UTC()
	sla := params.FreshnessSLA
	if sla == 0 {
		sla = fx.DefaultFreshnessSLA
	}
	src := fx.RateSource{
		ID:            id,
		Code:          params.Code,
		Name:          params.Name,
		BaseCurrency:  params.BaseCurrency,
		QuoteCurrency: params.QuoteCurrency,
		IsAutomated:   params.IsAutomated,
		FreshnessSLA:  sla,
		Active:        params.Active,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	s.sourcesByID[id] = src
	s.sourcesByCode[src.Code] = id
	return src, nil
}

// ListLatest returns the newest observation per source ordered by source_code.
func (s *Store) ListLatest(_ context.Context, activeOnly bool) ([]fx.RateObservation, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	latest := make(map[uuid.UUID]fx.RateObservation, len(s.sourcesByID))
	for _, obs := range s.observations {
		src, ok := s.sourcesByID[obs.SourceID]
		if !ok || (activeOnly && !src.Active) {
			continue
		}
		cur, exists := latest[obs.SourceID]
		if !exists || obs.EffectiveDate.After(cur.EffectiveDate) {
			latest[obs.SourceID] = obs
		}
	}
	out := make([]fx.RateObservation, 0, len(latest))
	for _, obs := range latest {
		out = append(out, obs)
	}
	slices.SortFunc(out, func(a, b fx.RateObservation) int {
		return cmp.Compare(a.SourceCode, b.SourceCode)
	})
	return out, nil
}

// GetLatest returns the newest observation for sourceID on or before asOf (when non-zero).
func (s *Store) GetLatest(_ context.Context, sourceID uuid.UUID, asOf fx.CalendarDate) (fx.RateObservation, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var best fx.RateObservation
	found := false
	for _, obs := range s.observations {
		if obs.SourceID != sourceID {
			continue
		}
		if !asOf.IsZero() && obs.EffectiveDate.After(asOf) {
			continue
		}
		if !found || obs.EffectiveDate.After(best.EffectiveDate) {
			best = obs
			found = true
		}
	}
	if !found {
		return fx.RateObservation{}, errkind.New(errkind.KindNotFound, fx.ErrRateNotFound)
	}
	return best, nil
}

// GetOnDate returns the observation for sourceID on an exact calendar date.
func (s *Store) GetOnDate(_ context.Context, sourceID uuid.UUID, date fx.CalendarDate) (fx.RateObservation, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	obs, ok := s.observations[obsKey{sourceID: sourceID, date: date}]
	if !ok {
		return fx.RateObservation{}, errkind.New(errkind.KindNotFound, fx.ErrRateNotFound)
	}
	return obs, nil
}

// ListHistory returns observations for sourceID within [from, to], ordered by effective_date descending.
func (s *Store) ListHistory(_ context.Context, sourceID uuid.UUID, from, to fx.CalendarDate, limit int) ([]fx.RateObservation, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]fx.RateObservation, 0)
	for _, obs := range s.observations {
		if obs.SourceID != sourceID {
			continue
		}
		if !from.IsZero() && obs.EffectiveDate.Before(from) {
			continue
		}
		if !to.IsZero() && obs.EffectiveDate.After(to) {
			continue
		}
		out = append(out, obs)
	}
	slices.SortFunc(out, func(a, b fx.RateObservation) int {
		return b.EffectiveDate.Compare(a.EffectiveDate)
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// UpsertRate inserts or updates a daily observation, preserving manual overrides against automated writes.
func (s *Store) UpsertRate(_ context.Context, rec fx.UpsertRateRecord) (fx.RateObservation, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.sourcesByID[rec.Source.ID]; !ok {
		return fx.RateObservation{}, false, errkind.New(errkind.KindNotFound, fx.ErrSourceNotFound)
	}

	now := time.Now().UTC()
	observedAt := rec.ObservedAt
	if observedAt.IsZero() {
		observedAt = now
	}
	key := obsKey{sourceID: rec.Source.ID, date: rec.EffectiveDate}
	if existing, ok := s.observations[key]; ok {
		if !existing.IsAutomated && rec.IsAutomated {
			return existing, false, nil
		}
		existing.Rate = rec.Rate
		existing.IsAutomated = rec.IsAutomated
		existing.ObservedAt = observedAt.UTC()
		existing.RawProvider = rec.RawProvider
		existing.SetBy = rec.SetBy
		existing.UpdatedAt = now
		s.observations[key] = existing
		return existing, true, nil
	}

	id, err := uuid.NewV7()
	if err != nil {
		return fx.RateObservation{}, false, fmt.Errorf("fx memory: generate observation id: %w", err)
	}
	obs := fx.RateObservation{
		ID:            id,
		SourceID:      rec.Source.ID,
		SourceCode:    rec.Source.Code,
		BaseCurrency:  rec.Source.BaseCurrency,
		QuoteCurrency: rec.Source.QuoteCurrency,
		EffectiveDate: rec.EffectiveDate,
		Rate:          rec.Rate,
		IsAutomated:   rec.IsAutomated,
		ObservedAt:    observedAt.UTC(),
		RawProvider:   rec.RawProvider,
		SetBy:         rec.SetBy,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	s.observations[key] = obs
	return obs, true, nil
}
