package fx

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Option configures a Service.
type Option func(*Service)

// WithClock overrides the clock used for timestamps and staleness calculations.
func WithClock(clock func() time.Time) Option {
	return func(s *Service) {
		if clock != nil {
			s.now = clock
		}
	}
}

// WithLocation overrides the timezone used to derive calendar dates when omitted.
func WithLocation(loc *time.Location) Option {
	return func(s *Service) {
		if loc != nil {
			s.loc = loc
		}
	}
}

// WithOnRateUpdated registers a hook invoked whenever an observation is stored
// by UpsertManualRate or updated by SyncFromProvider. Returning an error aborts
// the operation and surfaces it to the caller (useful for transactional outbox
// appends or threshold evaluation).
func WithOnRateUpdated(fn func(context.Context, RateObservation) error) Option {
	return func(s *Service) {
		s.onRateUpdated = fn
	}
}

// Service implements exchange-rate source management, observations, sync, and conversion quotes.
type Service struct {
	store         Store
	now           func() time.Time
	loc           *time.Location
	onRateUpdated func(context.Context, RateObservation) error
}

// NewService constructs a Service over store.
func NewService(store Store, opts ...Option) *Service {
	s := &Service{
		store: store,
		now:   time.Now,
		loc:   DefaultLocation,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// ListSources returns configured rate sources ordered by code.
func (s *Service) ListSources(ctx context.Context, activeOnly bool) ([]RateSource, error) {
	if s.store == nil {
		return nil, invalid(ErrNilStore)
	}
	return s.store.ListSources(ctx, activeOnly)
}

// CreateSource validates and persists a new rate source.
func (s *Service) CreateSource(ctx context.Context, params CreateSourceParams) (RateSource, error) {
	if s.store == nil {
		return RateSource{}, invalid(ErrNilStore)
	}
	params.Code = strings.TrimSpace(params.Code)
	params.Name = strings.TrimSpace(params.Name)
	params.BaseCurrency = NormalizeCurrencyCode(params.BaseCurrency)
	params.QuoteCurrency = NormalizeCurrencyCode(params.QuoteCurrency)
	if params.FreshnessSLA == 0 {
		params.FreshnessSLA = DefaultFreshnessSLA
	}

	if err := ValidateSourceCode(params.Code); err != nil {
		return RateSource{}, err
	}
	if params.Name == "" || len(params.Name) > 120 {
		return RateSource{}, invalid(fmt.Errorf("%w: name must be 1..120 characters", ErrInvalidSource))
	}
	if err := ValidateCurrencyCode(params.BaseCurrency); err != nil {
		return RateSource{}, err
	}
	if err := ValidateCurrencyCode(params.QuoteCurrency); err != nil {
		return RateSource{}, err
	}
	if params.BaseCurrency == params.QuoteCurrency {
		return RateSource{}, invalid(fmt.Errorf("%w: base and quote currencies must differ", ErrInvalidSource))
	}
	if params.FreshnessSLA < 0 {
		return RateSource{}, invalid(fmt.Errorf("%w: freshness SLA must be positive", ErrInvalidSource))
	}

	return s.store.CreateSource(ctx, params)
}

// ListLatest returns the newest observation per source with staleness evaluated against now.
func (s *Service) ListLatest(ctx context.Context, activeOnly bool) ([]RateObservation, error) {
	if s.store == nil {
		return nil, invalid(ErrNilStore)
	}
	sources, err := s.store.ListSources(ctx, activeOnly)
	if err != nil {
		return nil, err
	}
	slaByCode := make(map[string]time.Duration, len(sources))
	for _, src := range sources {
		slaByCode[src.Code] = src.FreshnessSLA
	}

	observations, err := s.store.ListLatest(ctx, activeOnly)
	if err != nil {
		return nil, err
	}
	now := s.now()
	for i := range observations {
		observations[i].Stale = IsStale(observations[i].ObservedAt, now, slaByCode[observations[i].SourceCode])
	}
	return observations, nil
}

// GetLatest returns the newest observation for sourceCode on or before asOf (when set).
func (s *Service) GetLatest(ctx context.Context, sourceCode string, asOf CalendarDate) (RateObservation, error) {
	if s.store == nil {
		return RateObservation{}, invalid(ErrNilStore)
	}
	src, err := s.lookupSource(ctx, sourceCode)
	if err != nil {
		return RateObservation{}, err
	}
	if !asOf.IsZero() && !asOf.Valid() {
		return RateObservation{}, invalid(fmt.Errorf("%w: %s", ErrInvalidDate, asOf))
	}

	obs, err := s.store.GetLatest(ctx, src.ID, asOf)
	if err != nil {
		return RateObservation{}, err
	}
	obs.Stale = IsStale(obs.ObservedAt, s.now(), src.FreshnessSLA)
	return obs, nil
}

// GetOnDate returns the observation for sourceCode on an exact calendar date.
func (s *Service) GetOnDate(ctx context.Context, sourceCode string, date CalendarDate) (RateObservation, error) {
	if s.store == nil {
		return RateObservation{}, invalid(ErrNilStore)
	}
	src, err := s.lookupSource(ctx, sourceCode)
	if err != nil {
		return RateObservation{}, err
	}
	if !date.Valid() {
		return RateObservation{}, invalid(fmt.Errorf("%w: %s", ErrInvalidDate, date))
	}

	obs, err := s.store.GetOnDate(ctx, src.ID, date)
	if err != nil {
		return RateObservation{}, err
	}
	obs.Stale = IsStale(obs.ObservedAt, s.now(), src.FreshnessSLA)
	return obs, nil
}

// ListHistory returns historical observations for sourceCode ordered by effective_date descending.
func (s *Service) ListHistory(ctx context.Context, params ListHistoryParams) ([]RateObservation, error) {
	if s.store == nil {
		return nil, invalid(ErrNilStore)
	}
	src, err := s.lookupSource(ctx, params.SourceCode)
	if err != nil {
		return nil, err
	}
	if !params.From.IsZero() && !params.From.Valid() {
		return nil, invalid(fmt.Errorf("%w: invalid from date %s", ErrInvalidDate, params.From))
	}
	if !params.To.IsZero() && !params.To.Valid() {
		return nil, invalid(fmt.Errorf("%w: invalid to date %s", ErrInvalidDate, params.To))
	}
	if !params.From.IsZero() && !params.To.IsZero() && params.From.After(params.To) {
		return nil, invalid(fmt.Errorf("%w: from date %s is after to date %s", ErrInvalidDate, params.From, params.To))
	}

	limit := params.Limit
	if limit <= 0 {
		limit = DefaultHistoryLimit
	}
	if limit > MaxHistoryLimit {
		limit = MaxHistoryLimit
	}

	observations, err := s.store.ListHistory(ctx, src.ID, params.From, params.To, limit)
	if err != nil {
		return nil, err
	}
	now := s.now()
	for i := range observations {
		observations[i].Stale = IsStale(observations[i].ObservedAt, now, src.FreshnessSLA)
	}
	return observations, nil
}

// UpsertManualRate records or overrides a daily observation manually.
func (s *Service) UpsertManualRate(ctx context.Context, params UpsertRateParams) (RateObservation, error) {
	if s.store == nil {
		return RateObservation{}, invalid(ErrNilStore)
	}
	src, err := s.lookupSource(ctx, params.SourceCode)
	if err != nil {
		return RateObservation{}, err
	}
	if !params.EffectiveDate.Valid() {
		return RateObservation{}, invalid(fmt.Errorf("%w: %s", ErrInvalidDate, params.EffectiveDate))
	}
	if err := ValidateRate(params.Rate); err != nil {
		return RateObservation{}, err
	}

	now := s.now().UTC()
	observedAt := params.ObservedAt
	if observedAt.IsZero() {
		observedAt = now
	}
	provider := strings.TrimSpace(params.RawProvider)
	if provider == "" {
		provider = ManualProviderLabel
	}
	if len(provider) > 64 {
		return RateObservation{}, invalid(fmt.Errorf("%w: raw_provider exceeds 64 characters", ErrInvalidRate))
	}
	setBy := strings.TrimSpace(params.SetBy)
	if len(setBy) > 128 {
		return RateObservation{}, invalid(fmt.Errorf("%w: set_by exceeds 128 characters", ErrInvalidRate))
	}

	obs, _, err := s.store.UpsertRate(ctx, UpsertRateRecord{
		Source:        src,
		EffectiveDate: params.EffectiveDate,
		Rate:          params.Rate,
		IsAutomated:   false,
		ObservedAt:    observedAt.UTC(),
		RawProvider:   provider,
		SetBy:         setBy,
	})
	if err != nil {
		return RateObservation{}, err
	}
	obs.Stale = IsStale(obs.ObservedAt, now, src.FreshnessSLA)
	if s.onRateUpdated != nil {
		if err := s.onRateUpdated(ctx, obs); err != nil {
			return RateObservation{}, fmt.Errorf("fx: on rate updated: %w", err)
		}
	}
	return obs, nil
}

// SyncFromProvider fetches rates from provider and upserts automated observations.
// Existing manual observations on the same (source, effective_date) are preserved.
func (s *Service) SyncFromProvider(ctx context.Context, provider RateProvider) (SyncResult, error) {
	if s.store == nil {
		return SyncResult{}, invalid(ErrNilStore)
	}
	if provider == nil {
		return SyncResult{}, invalid(ErrNilProvider)
	}

	res := SyncResult{Provider: provider.Name()}
	rates, err := provider.Fetch(ctx)
	if err != nil {
		return res, fmt.Errorf("fx: fetch from %s: %w", provider.Name(), err)
	}
	res.Fetched = len(rates)
	now := s.now().UTC()

	for _, fr := range rates {
		src, err := s.store.GetSourceByCode(ctx, strings.TrimSpace(fr.SourceCode))
		if err != nil {
			if errors.Is(err, ErrSourceNotFound) {
				res.SkippedUnknown++
				continue
			}
			return res, err
		}
		if !src.Active || !src.IsAutomated {
			res.SkippedInactive++
			continue
		}
		rounded := fr.Rate.Round(MaxRateScale)
		if err := ValidateRate(rounded); err != nil {
			res.SkippedInvalid++
			continue
		}
		observedAt := fr.ObservedAt
		if observedAt.IsZero() {
			observedAt = now
		}
		effectiveDate := fr.EffectiveDate
		if effectiveDate.IsZero() {
			effectiveDate = CalendarDateFromTime(observedAt, s.loc)
		}
		if !effectiveDate.Valid() {
			res.SkippedInvalid++
			continue
		}
		rawProvider := strings.TrimSpace(fr.RawProvider)
		if rawProvider == "" {
			rawProvider = provider.Name()
		}

		obs, updated, err := s.store.UpsertRate(ctx, UpsertRateRecord{
			Source:        src,
			EffectiveDate: effectiveDate,
			Rate:          rounded,
			IsAutomated:   true,
			ObservedAt:    observedAt.UTC(),
			RawProvider:   rawProvider,
		})
		if err != nil {
			return res, err
		}
		if updated {
			obs.Stale = IsStale(obs.ObservedAt, now, src.FreshnessSLA)
			res.Updated++
			res.UpdatedObservations = append(res.UpdatedObservations, obs)
			if s.onRateUpdated != nil {
				if err := s.onRateUpdated(ctx, obs); err != nil {
					return res, fmt.Errorf("fx: on rate updated: %w", err)
				}
			}
		} else {
			res.SkippedManual++
		}
	}

	return res, nil
}

// QuoteConversion converts an amount using the source's latest observation on or before asOf.
func (s *Service) QuoteConversion(ctx context.Context, params QuoteParams) (ConversionQuote, error) {
	if s.store == nil {
		return ConversionQuote{}, invalid(ErrNilStore)
	}
	src, err := s.lookupSource(ctx, params.SourceCode)
	if err != nil {
		return ConversionQuote{}, err
	}
	from := NormalizeCurrencyCode(params.FromCurrency)
	to := NormalizeCurrencyCode(params.ToCurrency)
	if err := ValidateCurrencyCode(from); err != nil {
		return ConversionQuote{}, err
	}
	if err := ValidateCurrencyCode(to); err != nil {
		return ConversionQuote{}, err
	}
	if !params.AsOf.IsZero() && !params.AsOf.Valid() {
		return ConversionQuote{}, invalid(fmt.Errorf("%w: %s", ErrInvalidDate, params.AsOf))
	}

	var inverted bool
	switch {
	case from == src.BaseCurrency && to == src.QuoteCurrency:
		inverted = false
	case from == src.QuoteCurrency && to == src.BaseCurrency:
		inverted = true
	default:
		return ConversionQuote{}, invalid(fmt.Errorf("%w: %s->%s does not match %s (%s/%s)",
			ErrCurrencyMismatch, from, to, src.Code, src.BaseCurrency, src.QuoteCurrency))
	}

	obs, err := s.store.GetLatest(ctx, src.ID, params.AsOf)
	if err != nil {
		return ConversionQuote{}, err
	}
	if !obs.Rate.IsPositive() {
		return ConversionQuote{}, invalid(ErrInvalidRate)
	}
	obs.Stale = IsStale(obs.ObservedAt, s.now(), src.FreshnessSLA)

	converted := params.Amount.Mul(obs.Rate).Round(MaxRateScale)
	if inverted {
		converted = params.Amount.DivRound(obs.Rate, MaxRateScale)
	}

	return ConversionQuote{
		SourceCode:      src.Code,
		FromCurrency:    from,
		ToCurrency:      to,
		Amount:          params.Amount,
		ConvertedAmount: converted,
		Inverted:        inverted,
		Observation:     obs,
		Stale:           obs.Stale,
	}, nil
}

func (s *Service) lookupSource(ctx context.Context, code string) (RateSource, error) {
	code = strings.TrimSpace(code)
	if err := ValidateSourceCode(code); err != nil {
		return RateSource{}, err
	}
	return s.store.GetSourceByCode(ctx, code)
}
