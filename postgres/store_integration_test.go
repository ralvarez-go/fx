//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.ralva.dev/lib/db/postgres/migrate"
	"go.ralva.dev/lib/db/postgres/pgtest"

	"go.ralva.dev/fx"
	"go.ralva.dev/fx/fxtest"
	"go.ralva.dev/fx/postgres"
)

func TestStoreConformance_Postgres(t *testing.T) {
	cfg := pgtest.Config{
		Migrate: func(ctx context.Context, dsn string) error {
			return migrate.UpDSN(ctx, dsn, postgres.MigrationConfig())
		},
	}

	pool := pgtest.NewPool(t, cfg)
	store := postgres.New(pool)

	// Verify seeded default sources exist from migration 00002.
	sources, err := store.ListSources(context.Background(), true)
	require.NoError(t, err)
	codes := make([]string, 0, len(sources))
	for _, s := range sources {
		codes = append(codes, s.Code)
	}
	assert.Contains(t, codes, fx.SourceCodeBCVUSD)
	assert.Contains(t, codes, fx.SourceCodeBCVEUR)
	assert.Contains(t, codes, fx.SourceCodeBinance)
	assert.Contains(t, codes, fx.SourceCodeStreet)

	fxtest.RunStoreConformance(t, func(t *testing.T) fx.Store {
		t.Helper()
		_, err := pool.Exec(context.Background(), "DELETE FROM rate_observations")
		require.NoError(t, err)
		_, err = pool.Exec(context.Background(), "DELETE FROM rate_sources WHERE code NOT IN ('bcv_usd', 'bcv_eur', 'binance', 'street')")
		require.NoError(t, err)
		return store
	})
}
