// Package dolarapi fetches Venezuelan USD/EUR exchange rates from ve.dolarapi.com.
package dolarapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"go.ralva.dev/fx"
)

const (
	// ProviderName identifies this adapter in SyncResult and raw_provider.
	ProviderName = "dolarapi"
	// DefaultBaseURL is ve.dolarapi.com's production base URL.
	DefaultBaseURL = "https://ve.dolarapi.com"
	// DefaultTimeout bounds outbound requests when callers pass a nil http.Client.
	DefaultTimeout = 10 * time.Second
)

type entry struct {
	Moneda             string          `json:"moneda"`
	Fuente             string          `json:"fuente"`
	Promedio           decimal.Decimal `json:"promedio"`
	FechaActualizacion string          `json:"fechaActualizacion"`
}

// Client implements fx.RateProvider against ve.dolarapi.com.
type Client struct {
	httpClient *http.Client
	baseURL    string
}

// New constructs a dolarapi Client. When httpClient is nil, a client with
// DefaultTimeout is used. When baseURL is empty, DefaultBaseURL is used.
func New(httpClient *http.Client, baseURL string) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: DefaultTimeout}
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Client{httpClient: httpClient, baseURL: baseURL}
}

// Name returns ProviderName.
func (c *Client) Name() string { return ProviderName }

// Fetch retrieves USD and EUR quotes and maps oficial -> bcv_usd/bcv_eur and
// USD paralelo -> binance. Non-positive quotes are skipped.
func (c *Client) Fetch(ctx context.Context) ([]fx.FetchedRate, error) {
	usd, err := c.fetchEntries(ctx, "/v1/dolares")
	if err != nil {
		return nil, fmt.Errorf("dolarapi: fetch USD rates: %w", err)
	}
	eur, err := c.fetchEntries(ctx, "/v1/euros")
	if err != nil {
		return nil, fmt.Errorf("dolarapi: fetch EUR rates: %w", err)
	}

	rates := make([]fx.FetchedRate, 0, 3)
	for _, e := range usd {
		if !e.Promedio.IsPositive() {
			continue
		}
		switch e.Fuente {
		case "oficial":
			rates = append(rates, toFetchedRate(fx.SourceCodeBCVUSD, e))
		case "paralelo":
			rates = append(rates, toFetchedRate(fx.SourceCodeBinance, e))
		}
	}
	for _, e := range eur {
		if !e.Promedio.IsPositive() {
			continue
		}
		if e.Fuente == "oficial" {
			rates = append(rates, toFetchedRate(fx.SourceCodeBCVEUR, e))
		}
	}
	return rates, nil
}

func toFetchedRate(code string, e entry) fx.FetchedRate {
	var observedAt time.Time
	if ts, err := time.Parse(time.RFC3339, e.FechaActualizacion); err == nil {
		observedAt = ts.UTC()
	}
	return fx.FetchedRate{
		SourceCode:  code,
		Rate:        e.Promedio,
		ObservedAt:  observedAt,
		RawProvider: ProviderName,
	}
}

func (c *Client) fetchEntries(ctx context.Context, path string) ([]entry, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("do request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %d from %s", resp.StatusCode, path)
	}

	var entries []entry
	if err := json.NewDecoder(resp.Body).Decode(&entries); err != nil {
		return nil, fmt.Errorf("decode response from %s: %w", path, err)
	}
	return entries, nil
}
