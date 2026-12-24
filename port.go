package fx

import (
	"context"

	"github.com/google/uuid"
)

// Store persists rate sources and daily rate observations.
type Store interface {
	ListSources(ctx context.Context, activeOnly bool) ([]RateSource, error)
	GetSourceByCode(ctx context.Context, code string) (RateSource, error)
	CreateSource(ctx context.Context, params CreateSourceParams) (RateSource, error)
	ListLatest(ctx context.Context, activeOnly bool) ([]RateObservation, error)
	GetLatest(ctx context.Context, sourceID uuid.UUID, asOf CalendarDate) (RateObservation, error)
	GetOnDate(ctx context.Context, sourceID uuid.UUID, date CalendarDate) (RateObservation, error)
	ListHistory(ctx context.Context, sourceID uuid.UUID, from, to CalendarDate, limit int) ([]RateObservation, error)
	// UpsertRate inserts or updates the daily observation for (source, effective_date).
	// When rec.IsAutomated is true and the existing row is manual (is_automated=false),
	// the existing row is preserved and updated is returned as false.
	UpsertRate(ctx context.Context, rec UpsertRateRecord) (obs RateObservation, updated bool, err error)
}

// RateProvider fetches exchange-rate quotes from an external source.
type RateProvider interface {
	Name() string
	Fetch(ctx context.Context) ([]FetchedRate, error)
}
