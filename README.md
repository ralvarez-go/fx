# fx

Reusable Go domain library for multi-source exchange-rate observations, exact
decimal conversion quotes, and provider sync (`go.ralva.dev/fx`).

## Features

- **Exact decimal precision** via `shopspring/decimal` (`NUMERIC(20,8)` — never
  `float64`).
- **Source & observation model** with timezone-free `CalendarDate` values,
  configurable staleness SLAs (`DefaultFreshnessSLA = 24h`), and
  `errkind`-classified errors.
- **Manual precedence**: automated provider upserts never overwrite manual
  observations (`is_automated = false`).
- **Update hooks**: `WithOnRateUpdated` fires when observations are written via
  `UpsertManualRate` or `SyncFromProvider` (useful for outbox appends or
  threshold checks).
- **Pluggable storage**: `memory` store for tests/dev and `postgres` (`pgxpool`)
  with embedded goose migrations, verified by a shared conformance suite.

## Layout

| Package | Role |
| --- | --- |
| `go.ralva.dev/fx` | Entities (`RateSource`, `RateObservation`, `CalendarDate`, `ConversionQuote`), errors, `Store`/`RateProvider` ports, and `Service` use cases. Zero DB or HTTP driver imports. |
| `memory/` | In-memory `fx.Store` implementation for tests and local development. |
| `postgres/` | `pgxpool`-backed `fx.Store` plus embedded goose migrations (`fx_goose_db_version`). |
| `provider/dolarapi/` | HTTP adapter for `ve.dolarapi.com` (`bcv_usd`, `bcv_eur`, `binance`). |
| `fxtest/` | Shared conformance suite (`RunStoreConformance`) executed against both `memory` and `postgres`. |

## Installation

```sh
go get go.ralva.dev/fx
```

## Quick start

```go
store := memory.NewStore()
svc := fx.NewService(store,
	fx.WithLocation(fx.DefaultLocation),
	fx.WithOnRateUpdated(func(ctx context.Context, obs fx.RateObservation) error {
		return nil
	}),
)

sources, err := svc.ListSources(ctx, true)
latest, err := svc.ListLatest(ctx, true)
```

## Built-in source codes

- `bcv_usd` — official BCV USD/VES rate
- `bcv_eur` — official BCV EUR/VES rate
- `binance` — parallel-market USD/VES proxy
- `street` — manual-only street USD/VES rate

## Testing

```sh
go test ./...              # unit tests (root, memory, provider/dolarapi)
task test:integration      # Postgres store conformance (requires Docker)
```

## License

MIT — see [LICENSE](./LICENSE).
