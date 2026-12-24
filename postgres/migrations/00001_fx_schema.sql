-- +goose Up
-- +goose StatementBegin

CREATE TABLE IF NOT EXISTS rate_sources (
    id                    UUID PRIMARY KEY DEFAULT uuidv7(),
    code                  TEXT NOT NULL UNIQUE,
    name                  TEXT NOT NULL,
    base_currency         TEXT NOT NULL,
    quote_currency        TEXT NOT NULL,
    is_automated          BOOLEAN NOT NULL DEFAULT FALSE,
    freshness_sla_seconds BIGINT NOT NULL DEFAULT 86400,
    active                BOOLEAN NOT NULL DEFAULT TRUE,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT rate_sources_code_format_check CHECK (code ~ '^[a-z0-9][a-z0-9_.-]{1,63}$'),
    CONSTRAINT rate_sources_base_currency_check CHECK (base_currency ~ '^[A-Z0-9]{2,12}$'),
    CONSTRAINT rate_sources_quote_currency_check CHECK (quote_currency ~ '^[A-Z0-9]{2,12}$'),
    CONSTRAINT rate_sources_distinct_currencies_check CHECK (base_currency <> quote_currency),
    CONSTRAINT rate_sources_sla_positive_check CHECK (freshness_sla_seconds > 0)
);

CREATE TABLE IF NOT EXISTS rate_observations (
    id             UUID PRIMARY KEY DEFAULT uuidv7(),
    source_id      UUID NOT NULL REFERENCES rate_sources(id) ON DELETE RESTRICT,
    effective_date DATE NOT NULL,
    rate           NUMERIC(20, 8) NOT NULL,
    is_automated   BOOLEAN NOT NULL DEFAULT FALSE,
    observed_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    raw_provider   TEXT NOT NULL DEFAULT '',
    set_by         TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT rate_observations_rate_positive_check CHECK (rate > 0),
    CONSTRAINT rate_observations_source_date_key UNIQUE (source_id, effective_date)
);

CREATE INDEX IF NOT EXISTS rate_observations_source_date_desc_idx
    ON rate_observations (source_id, effective_date DESC);

CREATE INDEX IF NOT EXISTS rate_observations_effective_date_idx
    ON rate_observations (effective_date DESC);

-- +goose StatementEnd
