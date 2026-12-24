package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
	pghelper "go.ralva.dev/lib/db/postgres"
	"go.ralva.dev/lib/errkind"

	"go.ralva.dev/fx"
)

// Store implements fx.Store backed by PostgreSQL.
type Store struct {
	pool *pgxpool.Pool
}

// New constructs a Postgres Store over pool.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// ListSources returns configured rate sources ordered by code.
func (s *Store) ListSources(ctx context.Context, activeOnly bool) ([]fx.RateSource, error) {
	query := `
		SELECT id, code, name, base_currency, quote_currency, is_automated,
		       freshness_sla_seconds, active, created_at, updated_at
		FROM rate_sources`
	if activeOnly {
		query += ` WHERE active = TRUE`
	}
	query += ` ORDER BY code ASC`

	rows, err := s.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("fx postgres: list sources: %w", err)
	}
	defer rows.Close()

	out := make([]fx.RateSource, 0)
	for rows.Next() {
		src, err := scanSource(rows)
		if err != nil {
			return nil, fmt.Errorf("fx postgres: scan source: %w", err)
		}
		out = append(out, src)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("fx postgres: list sources rows: %w", err)
	}
	return out, nil
}

// GetSourceByCode returns the source with the given code.
func (s *Store) GetSourceByCode(ctx context.Context, code string) (fx.RateSource, error) {
	const query = `
		SELECT id, code, name, base_currency, quote_currency, is_automated,
		       freshness_sla_seconds, active, created_at, updated_at
		FROM rate_sources
		WHERE code = $1`

	src, err := scanSource(s.pool.QueryRow(ctx, query, code))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fx.RateSource{}, errkind.New(errkind.KindNotFound, fx.ErrSourceNotFound)
		}
		return fx.RateSource{}, fmt.Errorf("fx postgres: get source %q: %w", code, err)
	}
	return src, nil
}

// CreateSource inserts a new rate source.
func (s *Store) CreateSource(ctx context.Context, params fx.CreateSourceParams) (fx.RateSource, error) {
	const query = `
		INSERT INTO rate_sources (code, name, base_currency, quote_currency, is_automated, freshness_sla_seconds, active)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, code, name, base_currency, quote_currency, is_automated,
		          freshness_sla_seconds, active, created_at, updated_at`

	slaSeconds := int64(params.FreshnessSLA / time.Second)
	if slaSeconds <= 0 {
		slaSeconds = int64(fx.DefaultFreshnessSLA / time.Second)
	}

	src, err := scanSource(s.pool.QueryRow(ctx, query,
		params.Code,
		params.Name,
		params.BaseCurrency,
		params.QuoteCurrency,
		params.IsAutomated,
		slaSeconds,
		params.Active,
	))
	if err != nil {
		if pghelper.IsUniqueViolation(err) {
			return fx.RateSource{}, errkind.New(errkind.KindConflict, fx.ErrSourceExists)
		}
		return fx.RateSource{}, fmt.Errorf("fx postgres: create source %q: %w", params.Code, err)
	}
	return src, nil
}

// ListLatest returns the newest observation per source ordered by source_code.
func (s *Store) ListLatest(ctx context.Context, activeOnly bool) ([]fx.RateObservation, error) {
	query := `
		SELECT DISTINCT ON (rs.code)
		       ro.id, ro.source_id, rs.code, rs.base_currency, rs.quote_currency,
		       ro.effective_date, ro.rate::text, ro.is_automated, ro.observed_at,
		       ro.raw_provider, ro.set_by, ro.created_at, ro.updated_at
		FROM rate_observations ro
		JOIN rate_sources rs ON rs.id = ro.source_id`
	if activeOnly {
		query += ` WHERE rs.active = TRUE`
	}
	query += ` ORDER BY rs.code ASC, ro.effective_date DESC`

	rows, err := s.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("fx postgres: list latest: %w", err)
	}
	defer rows.Close()

	return scanObservations(rows, "list latest")
}

// GetLatest returns the newest observation for sourceID on or before asOf (when non-zero).
func (s *Store) GetLatest(ctx context.Context, sourceID uuid.UUID, asOf fx.CalendarDate) (fx.RateObservation, error) {
	var (
		row pgx.Row
	)
	if asOf.IsZero() {
		const query = `
			SELECT ro.id, ro.source_id, rs.code, rs.base_currency, rs.quote_currency,
			       ro.effective_date, ro.rate::text, ro.is_automated, ro.observed_at,
			       ro.raw_provider, ro.set_by, ro.created_at, ro.updated_at
			FROM rate_observations ro
			JOIN rate_sources rs ON rs.id = ro.source_id
			WHERE ro.source_id = $1
			ORDER BY ro.effective_date DESC
			LIMIT 1`
		row = s.pool.QueryRow(ctx, query, sourceID)
	} else {
		const query = `
			SELECT ro.id, ro.source_id, rs.code, rs.base_currency, rs.quote_currency,
			       ro.effective_date, ro.rate::text, ro.is_automated, ro.observed_at,
			       ro.raw_provider, ro.set_by, ro.created_at, ro.updated_at
			FROM rate_observations ro
			JOIN rate_sources rs ON rs.id = ro.source_id
			WHERE ro.source_id = $1 AND ro.effective_date <= $2
			ORDER BY ro.effective_date DESC
			LIMIT 1`
		row = s.pool.QueryRow(ctx, query, sourceID, toPGDate(asOf))
	}

	obs, err := scanObservation(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fx.RateObservation{}, errkind.New(errkind.KindNotFound, fx.ErrRateNotFound)
		}
		return fx.RateObservation{}, fmt.Errorf("fx postgres: get latest: %w", err)
	}
	return obs, nil
}

// GetOnDate returns the observation for sourceID on an exact calendar date.
func (s *Store) GetOnDate(ctx context.Context, sourceID uuid.UUID, date fx.CalendarDate) (fx.RateObservation, error) {
	const query = `
		SELECT ro.id, ro.source_id, rs.code, rs.base_currency, rs.quote_currency,
		       ro.effective_date, ro.rate::text, ro.is_automated, ro.observed_at,
		       ro.raw_provider, ro.set_by, ro.created_at, ro.updated_at
		FROM rate_observations ro
		JOIN rate_sources rs ON rs.id = ro.source_id
		WHERE ro.source_id = $1 AND ro.effective_date = $2`

	obs, err := scanObservation(s.pool.QueryRow(ctx, query, sourceID, toPGDate(date)))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fx.RateObservation{}, errkind.New(errkind.KindNotFound, fx.ErrRateNotFound)
		}
		return fx.RateObservation{}, fmt.Errorf("fx postgres: get on date: %w", err)
	}
	return obs, nil
}

// ListHistory returns observations for sourceID in [from, to], ordered by effective_date descending.
func (s *Store) ListHistory(ctx context.Context, sourceID uuid.UUID, from, to fx.CalendarDate, limit int) ([]fx.RateObservation, error) {
	const query = `
		SELECT ro.id, ro.source_id, rs.code, rs.base_currency, rs.quote_currency,
		       ro.effective_date, ro.rate::text, ro.is_automated, ro.observed_at,
		       ro.raw_provider, ro.set_by, ro.created_at, ro.updated_at
		FROM rate_observations ro
		JOIN rate_sources rs ON rs.id = ro.source_id
		WHERE ro.source_id = $1
		  AND ($2::date IS NULL OR ro.effective_date >= $2::date)
		  AND ($3::date IS NULL OR ro.effective_date <= $3::date)
		ORDER BY ro.effective_date DESC
		LIMIT $4`

	rows, err := s.pool.Query(ctx, query, sourceID, nullablePGDate(from), nullablePGDate(to), limit)
	if err != nil {
		return nil, fmt.Errorf("fx postgres: list history: %w", err)
	}
	defer rows.Close()

	return scanObservations(rows, "list history")
}

// UpsertRate inserts or updates a daily observation. An automated write never overwrites
// an existing manual observation (updated is returned as false with the preserved row).
func (s *Store) UpsertRate(ctx context.Context, rec fx.UpsertRateRecord) (fx.RateObservation, bool, error) {
	const query = `
		INSERT INTO rate_observations (source_id, effective_date, rate, is_automated, observed_at, raw_provider, set_by)
		VALUES ($1, $2, $3::numeric(20,8), $4, $5, $6, $7)
		ON CONFLICT (source_id, effective_date) DO UPDATE SET
		    rate         = EXCLUDED.rate,
		    is_automated = EXCLUDED.is_automated,
		    observed_at  = EXCLUDED.observed_at,
		    raw_provider = EXCLUDED.raw_provider,
		    set_by       = EXCLUDED.set_by,
		    updated_at   = now()
		WHERE rate_observations.is_automated = TRUE OR EXCLUDED.is_automated = FALSE
		RETURNING id, source_id, effective_date, rate::text, is_automated,
		          observed_at, raw_provider, set_by, created_at, updated_at`

	observedAt := rec.ObservedAt
	if observedAt.IsZero() {
		observedAt = time.Now().UTC()
	}

	var (
		obs  fx.RateObservation
		dt   pgtype.Date
		rate string
	)
	err := s.pool.QueryRow(ctx, query,
		rec.Source.ID,
		toPGDate(rec.EffectiveDate),
		rec.Rate.StringFixed(fx.MaxRateScale),
		rec.IsAutomated,
		observedAt.UTC(),
		rec.RawProvider,
		rec.SetBy,
	).Scan(
		&obs.ID,
		&obs.SourceID,
		&dt,
		&rate,
		&obs.IsAutomated,
		&obs.ObservedAt,
		&obs.RawProvider,
		&obs.SetBy,
		&obs.CreatedAt,
		&obs.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			existing, getErr := s.GetOnDate(ctx, rec.Source.ID, rec.EffectiveDate)
			if getErr != nil {
				return fx.RateObservation{}, false, getErr
			}
			return existing, false, nil
		}
		if pghelper.IsForeignKeyViolation(err) {
			return fx.RateObservation{}, false, errkind.New(errkind.KindNotFound, fx.ErrSourceNotFound)
		}
		return fx.RateObservation{}, false, fmt.Errorf("fx postgres: upsert rate: %w", err)
	}

	parsedRate, err := decimal.NewFromString(rate)
	if err != nil {
		return fx.RateObservation{}, false, fmt.Errorf("fx postgres: parse rate %q: %w", rate, err)
	}
	obs.SourceCode = rec.Source.Code
	obs.BaseCurrency = rec.Source.BaseCurrency
	obs.QuoteCurrency = rec.Source.QuoteCurrency
	obs.EffectiveDate = fromPGDate(dt)
	obs.Rate = parsedRate
	return obs, true, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanSource(row rowScanner) (fx.RateSource, error) {
	var (
		src        fx.RateSource
		slaSeconds int64
	)
	if err := row.Scan(
		&src.ID,
		&src.Code,
		&src.Name,
		&src.BaseCurrency,
		&src.QuoteCurrency,
		&src.IsAutomated,
		&slaSeconds,
		&src.Active,
		&src.CreatedAt,
		&src.UpdatedAt,
	); err != nil {
		return fx.RateSource{}, fmt.Errorf("scan source: %w", err)
	}
	src.FreshnessSLA = time.Duration(slaSeconds) * time.Second
	return src, nil
}

func scanObservation(row rowScanner) (fx.RateObservation, error) {
	var (
		obs  fx.RateObservation
		dt   pgtype.Date
		rate string
	)
	if err := row.Scan(
		&obs.ID,
		&obs.SourceID,
		&obs.SourceCode,
		&obs.BaseCurrency,
		&obs.QuoteCurrency,
		&dt,
		&rate,
		&obs.IsAutomated,
		&obs.ObservedAt,
		&obs.RawProvider,
		&obs.SetBy,
		&obs.CreatedAt,
		&obs.UpdatedAt,
	); err != nil {
		return fx.RateObservation{}, fmt.Errorf("scan observation: %w", err)
	}
	parsedRate, err := decimal.NewFromString(rate)
	if err != nil {
		return fx.RateObservation{}, fmt.Errorf("parse rate %q: %w", rate, err)
	}
	obs.EffectiveDate = fromPGDate(dt)
	obs.Rate = parsedRate
	return obs, nil
}

func scanObservations(rows pgx.Rows, op string) ([]fx.RateObservation, error) {
	out := make([]fx.RateObservation, 0)
	for rows.Next() {
		obs, err := scanObservation(rows)
		if err != nil {
			return nil, fmt.Errorf("fx postgres: %s scan: %w", op, err)
		}
		out = append(out, obs)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("fx postgres: %s rows: %w", op, err)
	}
	return out, nil
}

func toPGDate(d fx.CalendarDate) pgtype.Date {
	return pgtype.Date{Time: d.Time(time.UTC), Valid: !d.IsZero()}
}

func nullablePGDate(d fx.CalendarDate) pgtype.Date {
	if d.IsZero() {
		return pgtype.Date{Valid: false}
	}
	return pgtype.Date{Time: d.Time(time.UTC), Valid: true}
}

func fromPGDate(d pgtype.Date) fx.CalendarDate {
	if !d.Valid {
		return fx.CalendarDate{}
	}
	return fx.CalendarDate{
		Year:  d.Time.Year(),
		Month: d.Time.Month(),
		Day:   d.Time.Day(),
	}
}
