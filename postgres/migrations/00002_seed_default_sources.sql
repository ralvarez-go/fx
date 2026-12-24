-- +goose Up
-- +goose StatementBegin

INSERT INTO rate_sources (code, name, base_currency, quote_currency, is_automated, freshness_sla_seconds, active)
VALUES
    ('bcv_usd', 'BCV USD', 'USD', 'VES', TRUE, 86400, TRUE),
    ('bcv_eur', 'BCV EUR', 'EUR', 'VES', TRUE, 86400, TRUE),
    ('binance', 'Binance P2P (Proxy)', 'USD', 'VES', TRUE, 86400, TRUE),
    ('street', 'Street', 'USD', 'VES', FALSE, 86400, TRUE)
ON CONFLICT (code) DO NOTHING;

-- +goose StatementEnd
