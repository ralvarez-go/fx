// Package fxtest provides shared conformance tests for fx.Store implementations.
package fxtest

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.ralva.dev/lib/errkind"

	"go.ralva.dev/fx"
)

// RunStoreConformance exercises the behavioral contract required of every fx.Store.
func RunStoreConformance(t *testing.T, newStore func(t *testing.T) fx.Store) {
	t.Helper()

	t.Run("sources CRUD and duplicate conflict", func(t *testing.T) {
		store := newStore(t)
		ctx := context.Background()

		_, err := store.GetSourceByCode(ctx, "missing_src")
		require.ErrorIs(t, err, fx.ErrSourceNotFound)
		kind, ok := errkind.KindOf(err)
		require.True(t, ok)
		assert.Equal(t, errkind.KindNotFound, kind)

		srcA, err := store.CreateSource(ctx, fx.CreateSourceParams{
			Code:          "z_test",
			Name:          "Z Test",
			BaseCurrency:  "USD",
			QuoteCurrency: "VES",
			IsAutomated:   true,
			FreshnessSLA:  12 * time.Hour,
			Active:        true,
		})
		require.NoError(t, err)
		assert.Equal(t, "z_test", srcA.Code)
		assert.Equal(t, 12*time.Hour, srcA.FreshnessSLA)

		_, err = store.CreateSource(ctx, fx.CreateSourceParams{
			Code:          "z_test",
			Name:          "Duplicate",
			BaseCurrency:  "USD",
			QuoteCurrency: "VES",
			Active:        true,
		})
		require.ErrorIs(t, err, fx.ErrSourceExists)
		kind, ok = errkind.KindOf(err)
		require.True(t, ok)
		assert.Equal(t, errkind.KindConflict, kind)

		_, err = store.CreateSource(ctx, fx.CreateSourceParams{
			Code:          "a_inactive",
			Name:          "Inactive",
			BaseCurrency:  "EUR",
			QuoteCurrency: "VES",
			Active:        false,
		})
		require.NoError(t, err)

		all, err := store.ListSources(ctx, false)
		require.NoError(t, err)
		assert.GreaterOrEqual(t, len(all), 2)
		for i := 1; i < len(all); i++ {
			assert.Less(t, all[i-1].Code, all[i].Code)
		}

		active, err := store.ListSources(ctx, true)
		require.NoError(t, err)
		for _, s := range active {
			assert.True(t, s.Active)
		}
	})

	t.Run("daily upsert preserves manual override", func(t *testing.T) {
		store := newStore(t)
		ctx := context.Background()

		src, err := store.CreateSource(ctx, fx.CreateSourceParams{
			Code:          "test_usd",
			Name:          "Test USD",
			BaseCurrency:  "USD",
			QuoteCurrency: "VES",
			IsAutomated:   true,
			FreshnessSLA:  24 * time.Hour,
			Active:        true,
		})
		require.NoError(t, err)

		day := fx.CalendarDate{Year: 2026, Month: time.December, Day: 20}
		t1 := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
		t2 := t1.Add(time.Hour)
		t3 := t2.Add(time.Hour)
		t4 := t3.Add(time.Hour)

		// Automated insert.
		obs, updated, err := store.UpsertRate(ctx, fx.UpsertRateRecord{
			Source:        src,
			EffectiveDate: day,
			Rate:          decimal.RequireFromString("50.12345678"),
			IsAutomated:   true,
			ObservedAt:    t1,
			RawProvider:   "dolarapi",
		})
		require.NoError(t, err)
		assert.True(t, updated)
		assert.Equal(t, "50.12345678", obs.Rate.StringFixed(8))

		// Automated refresh updates value and observed_at.
		obs, updated, err = store.UpsertRate(ctx, fx.UpsertRateRecord{
			Source:        src,
			EffectiveDate: day,
			Rate:          decimal.RequireFromString("51.00000001"),
			IsAutomated:   true,
			ObservedAt:    t2,
			RawProvider:   "dolarapi",
		})
		require.NoError(t, err)
		assert.True(t, updated)
		assert.Equal(t, "51.00000001", obs.Rate.StringFixed(8))

		// Manual override replaces automated row.
		obs, updated, err = store.UpsertRate(ctx, fx.UpsertRateRecord{
			Source:        src,
			EffectiveDate: day,
			Rate:          decimal.RequireFromString("52.50000000"),
			IsAutomated:   false,
			ObservedAt:    t3,
			RawProvider:   "manual",
			SetBy:         "operator-1",
		})
		require.NoError(t, err)
		assert.True(t, updated)
		assert.False(t, obs.IsAutomated)
		assert.Equal(t, "operator-1", obs.SetBy)

		// Automated sync MUST NOT overwrite the manual row.
		obs, updated, err = store.UpsertRate(ctx, fx.UpsertRateRecord{
			Source:        src,
			EffectiveDate: day,
			Rate:          decimal.RequireFromString("99.99999999"),
			IsAutomated:   true,
			ObservedAt:    t4,
			RawProvider:   "dolarapi",
		})
		require.NoError(t, err)
		assert.False(t, updated)
		assert.False(t, obs.IsAutomated)
		assert.Equal(t, "52.50000000", obs.Rate.StringFixed(8))

		// Manual update CAN replace an existing manual row.
		obs, updated, err = store.UpsertRate(ctx, fx.UpsertRateRecord{
			Source:        src,
			EffectiveDate: day,
			Rate:          decimal.RequireFromString("53.25000000"),
			IsAutomated:   false,
			ObservedAt:    t4,
			RawProvider:   "manual",
			SetBy:         "operator-2",
		})
		require.NoError(t, err)
		assert.True(t, updated)
		assert.Equal(t, "53.25000000", obs.Rate.StringFixed(8))
		assert.Equal(t, "operator-2", obs.SetBy)
	})

	t.Run("latest, on-date, and history queries", func(t *testing.T) {
		store := newStore(t)
		ctx := context.Background()

		activeSrc, err := store.CreateSource(ctx, fx.CreateSourceParams{
			Code:          "hist_usd",
			Name:          "Hist USD",
			BaseCurrency:  "USD",
			QuoteCurrency: "VES",
			IsAutomated:   true,
			FreshnessSLA:  24 * time.Hour,
			Active:        true,
		})
		require.NoError(t, err)

		inactiveSrc, err := store.CreateSource(ctx, fx.CreateSourceParams{
			Code:          "hist_old",
			Name:          "Hist Old",
			BaseCurrency:  "USD",
			QuoteCurrency: "VES",
			Active:        false,
		})
		require.NoError(t, err)

		d1 := fx.CalendarDate{Year: 2026, Month: time.December, Day: 10}
		d2 := fx.CalendarDate{Year: 2026, Month: time.December, Day: 12}
		d3 := fx.CalendarDate{Year: 2026, Month: time.December, Day: 15}
		baseTime := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

		for i, item := range []struct {
			d fx.CalendarDate
			r string
		}{
			{d1, "40.00000000"},
			{d2, "41.50000000"},
			{d3, "42.75000000"},
		} {
			_, _, err := store.UpsertRate(ctx, fx.UpsertRateRecord{
				Source:        activeSrc,
				EffectiveDate: item.d,
				Rate:          decimal.RequireFromString(item.r),
				IsAutomated:   true,
				ObservedAt:    baseTime.Add(time.Duration(i) * 24 * time.Hour),
				RawProvider:   "dolarapi",
			})
			require.NoError(t, err)
		}
		_, _, err = store.UpsertRate(ctx, fx.UpsertRateRecord{
			Source:        inactiveSrc,
			EffectiveDate: d3,
			Rate:          decimal.RequireFromString("39.00000000"),
			IsAutomated:   false,
			ObservedAt:    baseTime,
			RawProvider:   "manual",
		})
		require.NoError(t, err)

		latestActive, err := store.ListLatest(ctx, true)
		require.NoError(t, err)
		foundActive := false
		for _, obs := range latestActive {
			assert.NotEqual(t, "hist_old", obs.SourceCode)
			if obs.SourceCode == "hist_usd" {
				foundActive = true
				assert.Equal(t, d3, obs.EffectiveDate)
			}
		}
		assert.True(t, foundActive)

		latestAll, err := store.ListLatest(ctx, false)
		require.NoError(t, err)
		foundInactive := false
		for _, obs := range latestAll {
			if obs.SourceCode == "hist_old" {
				foundInactive = true
			}
		}
		assert.True(t, foundInactive)

		got, err := store.GetLatest(ctx, activeSrc.ID, fx.CalendarDate{})
		require.NoError(t, err)
		assert.Equal(t, d3, got.EffectiveDate)

		got, err = store.GetLatest(ctx, activeSrc.ID, fx.CalendarDate{Year: 2026, Month: time.December, Day: 13})
		require.NoError(t, err)
		assert.Equal(t, d2, got.EffectiveDate)

		_, err = store.GetLatest(ctx, activeSrc.ID, fx.CalendarDate{Year: 2026, Month: time.December, Day: 1})
		require.ErrorIs(t, err, fx.ErrRateNotFound)

		onDate, err := store.GetOnDate(ctx, activeSrc.ID, d2)
		require.NoError(t, err)
		assert.Equal(t, "41.50000000", onDate.Rate.StringFixed(8))

		_, err = store.GetOnDate(ctx, activeSrc.ID, fx.CalendarDate{Year: 2026, Month: time.December, Day: 11})
		require.ErrorIs(t, err, fx.ErrRateNotFound)

		hist, err := store.ListHistory(ctx, activeSrc.ID, d1, d2, 10)
		require.NoError(t, err)
		require.Len(t, hist, 2)
		assert.Equal(t, d2, hist[0].EffectiveDate)
		assert.Equal(t, d1, hist[1].EffectiveDate)

		histLimited, err := store.ListHistory(ctx, activeSrc.ID, fx.CalendarDate{}, fx.CalendarDate{}, 2)
		require.NoError(t, err)
		require.Len(t, histLimited, 2)
		assert.Equal(t, d3, histLimited[0].EffectiveDate)
		assert.Equal(t, d2, histLimited[1].EffectiveDate)
	})
}
