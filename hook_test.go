package fx_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.ralva.dev/fx"
	"go.ralva.dev/fx/memory"
)

type hookStubProvider struct {
	name  string
	rates []fx.FetchedRate
}

func (p hookStubProvider) Name() string { return p.name }
func (p hookStubProvider) Fetch(context.Context) ([]fx.FetchedRate, error) {
	return p.rates, nil
}

func TestRateObservationPairToken(t *testing.T) {
	obs := fx.RateObservation{BaseCurrency: "USD", QuoteCurrency: "VES"}
	assert.Equal(t, "usd-ves", obs.PairToken())
}

func TestOnRateUpdatedHookAndSyncResult(t *testing.T) {
	store := memory.New()
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	var seen []fx.RateObservation

	svc := fx.NewService(store,
		fx.WithClock(func() time.Time { return now }),
		fx.WithOnRateUpdated(func(_ context.Context, obs fx.RateObservation) error {
			seen = append(seen, obs)
			return nil
		}),
	)

	_, err := svc.CreateSource(t.Context(), fx.CreateSourceParams{
		Code:          fx.SourceCodeBCVUSD,
		Name:          "BCV USD",
		BaseCurrency:  "USD",
		QuoteCurrency: "VES",
		IsAutomated:   true,
		FreshnessSLA:  time.Hour,
		Active:        true,
	})
	require.NoError(t, err)

	// 1. Automated sync fires hook and records UpdatedObservations.
	day := fx.CalendarDateFromTime(now, time.UTC)
	res, err := svc.SyncFromProvider(t.Context(), hookStubProvider{
		name: "stub",
		rates: []fx.FetchedRate{
			{SourceCode: fx.SourceCodeBCVUSD, EffectiveDate: day, Rate: decimal.RequireFromString("50.25"), ObservedAt: now},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, res.Updated)
	require.Len(t, res.UpdatedObservations, 1)
	require.Len(t, seen, 1)
	assert.Equal(t, "usd-ves", seen[0].PairToken())

	// 2. Manual override fires hook.
	_, err = svc.UpsertManualRate(t.Context(), fx.UpsertRateParams{
		SourceCode:    fx.SourceCodeBCVUSD,
		EffectiveDate: day,
		Rate:          decimal.RequireFromString("51.00"),
	})
	require.NoError(t, err)
	require.Len(t, seen, 2)

	// 3. Automated sync skipping manual override does NOT fire hook.
	res, err = svc.SyncFromProvider(t.Context(), hookStubProvider{
		name: "stub",
		rates: []fx.FetchedRate{
			{SourceCode: fx.SourceCodeBCVUSD, EffectiveDate: day, Rate: decimal.RequireFromString("52.00"), ObservedAt: now},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, 0, res.Updated)
	assert.Equal(t, 1, res.SkippedManual)
	assert.Empty(t, res.UpdatedObservations)
	assert.Len(t, seen, 2)
}

func TestOnRateUpdatedPropagatesError(t *testing.T) {
	store := memory.New()
	boom := errors.New("outbox down")
	svc := fx.NewService(store, fx.WithOnRateUpdated(func(context.Context, fx.RateObservation) error {
		return boom
	}))
	_, err := svc.CreateSource(t.Context(), fx.CreateSourceParams{
		Code:          fx.SourceCodeBCVUSD,
		Name:          "BCV USD",
		BaseCurrency:  "USD",
		QuoteCurrency: "VES",
		IsAutomated:   true,
		FreshnessSLA:  time.Hour,
		Active:        true,
	})
	require.NoError(t, err)

	_, err = svc.UpsertManualRate(t.Context(), fx.UpsertRateParams{
		SourceCode:    fx.SourceCodeBCVUSD,
		EffectiveDate: fx.CalendarDateFromTime(time.Now(), time.UTC),
		Rate:          decimal.RequireFromString("50.00"),
	})
	require.ErrorIs(t, err, boom)
}
