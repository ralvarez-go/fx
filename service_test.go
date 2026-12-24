package fx_test

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.ralva.dev/fx"
	"go.ralva.dev/fx/memory"
)

type stubProvider struct {
	name  string
	rates []fx.FetchedRate
	err   error
}

func (p stubProvider) Name() string { return p.name }

func (p stubProvider) Fetch(_ context.Context) ([]fx.FetchedRate, error) {
	return p.rates, p.err
}

func TestService_SyncQuoteAndStaleness(t *testing.T) {
	now := time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
	store := memory.NewWithDefaults()
	svc := fx.NewService(store, fx.WithClock(func() time.Time { return now }))
	ctx := context.Background()

	// Seed a manual override for bcv_usd on 2026-12-24.
	today := fx.CalendarDateFromTime(now, fx.DefaultLocation)
	manual, err := svc.UpsertManualRate(ctx, fx.UpsertRateParams{
		SourceCode:    fx.SourceCodeBCVUSD,
		EffectiveDate: today,
		Rate:          decimal.RequireFromString("55.25000000"),
		SetBy:         "ops",
	})
	require.NoError(t, err)
	assert.False(t, manual.IsAutomated)
	assert.False(t, manual.Stale)

	// Automated sync tries to overwrite bcv_usd (must skip manual), writes binance, skips street & invalid & unknown.
	res, err := svc.SyncFromProvider(ctx, stubProvider{
		name: "dolarapi",
		rates: []fx.FetchedRate{
			{SourceCode: fx.SourceCodeBCVUSD, Rate: decimal.RequireFromString("99.00"), ObservedAt: now},
			{SourceCode: fx.SourceCodeBinance, Rate: decimal.RequireFromString("60.123456789"), ObservedAt: now},
			{SourceCode: fx.SourceCodeStreet, Rate: decimal.RequireFromString("62.00"), ObservedAt: now},
			{SourceCode: fx.SourceCodeBCVEUR, Rate: decimal.Zero, ObservedAt: now},
			{SourceCode: "unknown_src", Rate: decimal.RequireFromString("10.00"), ObservedAt: now},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, 5, res.Fetched)
	assert.Equal(t, 1, res.Updated)
	assert.Equal(t, 1, res.SkippedManual)
	assert.Equal(t, 1, res.SkippedInactive)
	assert.Equal(t, 1, res.SkippedInvalid)
	assert.Equal(t, 1, res.SkippedUnknown)

	// Confirm manual override survived and binance rounded cleanly to 8 decimals.
	gotBCV, err := svc.GetLatest(ctx, fx.SourceCodeBCVUSD, fx.CalendarDate{})
	require.NoError(t, err)
	assert.Equal(t, "55.25000000", gotBCV.Rate.StringFixed(8))

	gotBin, err := svc.GetLatest(ctx, fx.SourceCodeBinance, fx.CalendarDate{})
	require.NoError(t, err)
	assert.Equal(t, "60.12345679", gotBin.Rate.StringFixed(8))

	// Direct conversion quote (USD -> VES).
	direct, err := svc.QuoteConversion(ctx, fx.QuoteParams{
		SourceCode:   fx.SourceCodeBCVUSD,
		FromCurrency: "usd",
		ToCurrency:   "ves",
		Amount:       decimal.RequireFromString("10"),
	})
	require.NoError(t, err)
	assert.False(t, direct.Inverted)
	assert.Equal(t, "552.50000000", direct.ConvertedAmount.StringFixed(8))

	// Inverted conversion quote (VES -> USD).
	inv, err := svc.QuoteConversion(ctx, fx.QuoteParams{
		SourceCode:   fx.SourceCodeBCVUSD,
		FromCurrency: "VES",
		ToCurrency:   "USD",
		Amount:       decimal.RequireFromString("552.5"),
	})
	require.NoError(t, err)
	assert.True(t, inv.Inverted)
	assert.Equal(t, "10.00000000", inv.ConvertedAmount.StringFixed(8))

	// Currency mismatch.
	_, err = svc.QuoteConversion(ctx, fx.QuoteParams{
		SourceCode:   fx.SourceCodeBCVUSD,
		FromCurrency: "EUR",
		ToCurrency:   "VES",
		Amount:       decimal.RequireFromString("1"),
	})
	require.ErrorIs(t, err, fx.ErrCurrencyMismatch)

	// Advance clock past 24h SLA -> stale must be true.
	now = now.Add(25 * time.Hour)
	latest, err := svc.ListLatest(ctx, true)
	require.NoError(t, err)
	require.Len(t, latest, 2)
	for _, obs := range latest {
		assert.True(t, obs.Stale)
	}
}

func TestService_Validation(t *testing.T) {
	store := memory.NewWithDefaults()
	svc := fx.NewService(store)
	ctx := context.Background()

	_, err := svc.CreateSource(ctx, fx.CreateSourceParams{
		Code:          "same_pair",
		Name:          "Same Pair",
		BaseCurrency:  "USD",
		QuoteCurrency: "USD",
		Active:        true,
	})
	require.ErrorIs(t, err, fx.ErrInvalidSource)

	_, err = svc.UpsertManualRate(ctx, fx.UpsertRateParams{
		SourceCode:    fx.SourceCodeStreet,
		EffectiveDate: fx.CalendarDate{Year: 2026, Month: time.February, Day: 30},
		Rate:          decimal.RequireFromString("50"),
	})
	require.ErrorIs(t, err, fx.ErrInvalidDate)

	_, err = svc.UpsertManualRate(ctx, fx.UpsertRateParams{
		SourceCode:    fx.SourceCodeStreet,
		EffectiveDate: fx.CalendarDate{Year: 2026, Month: time.December, Day: 24},
		Rate:          decimal.RequireFromString("50.123456789"),
	})
	require.ErrorIs(t, err, fx.ErrInvalidRate)
}
