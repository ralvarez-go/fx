# fx — agent guide

Reusable Go domain library for multi-source exchange-rate observations (`go.ralva.dev/fx`).

## Layout

- Root `package fx` — entities (`RateSource`, `RateObservation`, `CalendarDate`, `ConversionQuote`), `errkind`-classified errors, `Store` and `RateProvider` ports, and `Service` use cases. Zero DB or HTTP driver imports.
- `memory/` — in-memory `fx.Store` implementation for tests and dev servers without Postgres.
- `fxtest/` — shared conformance suite (`RunStoreConformance`) executed against both `memory` and `postgres`.
- `provider/dolarapi/` — HTTP adapter for `ve.dolarapi.com` (`bcv_usd`, `bcv_eur`, `binance`).
- `postgres/` — `pgxpool`-backed `fx.Store` plus embedded goose migrations (`fx_goose_db_version`).

## Rules

- Exact decimal precision everywhere via `shopspring/decimal` (`NUMERIC(20,8)`); never `float64`.
- Automated upserts never overwrite manual observations (`is_automated = false`).
- Consumers of `ralvarates` must import `go.ralva.dev/ralvarates/client`, never `go.ralva.dev/fx`.
- Run `task check` before declaring changes done. Run `task test:integration` when touching `postgres/`.
