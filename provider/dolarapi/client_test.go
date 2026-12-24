package dolarapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.ralva.dev/fx"
	"go.ralva.dev/fx/provider/dolarapi"
)

func TestClient_Fetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/dolares":
			_, _ = w.Write([]byte(`[
				{"moneda":"USD","fuente":"oficial","promedio":52.1234,"fechaActualizacion":"2026-12-24T13:00:00Z"},
				{"moneda":"USD","fuente":"paralelo","promedio":61.5,"fechaActualizacion":"2026-12-24T13:05:00Z"},
				{"moneda":"USD","fuente":"bitcoin","promedio":62.0,"fechaActualizacion":"2026-12-24T13:05:00Z"}
			]`))
		case "/v1/euros":
			_, _ = w.Write([]byte(`[
				{"moneda":"EUR","fuente":"oficial","promedio":56.789,"fechaActualizacion":"2026-12-24T13:00:00Z"},
				{"moneda":"EUR","fuente":"paralelo","promedio":0,"fechaActualizacion":"2026-12-24T13:00:00Z"}
			]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := dolarapi.New(srv.Client(), srv.URL)
	assert.Equal(t, dolarapi.ProviderName, client.Name())

	rates, err := client.Fetch(context.Background())
	require.NoError(t, err)
	require.Len(t, rates, 3)

	assert.Equal(t, fx.SourceCodeBCVUSD, rates[0].SourceCode)
	assert.Equal(t, "52.1234", rates[0].Rate.String())
	assert.Equal(t, time.Date(2026, 12, 24, 13, 0, 0, 0, time.UTC), rates[0].ObservedAt)

	assert.Equal(t, fx.SourceCodeBinance, rates[1].SourceCode)
	assert.Equal(t, "61.5", rates[1].Rate.String())

	assert.Equal(t, fx.SourceCodeBCVEUR, rates[2].SourceCode)
	assert.Equal(t, "56.789", rates[2].Rate.String())
}

func TestClient_SkipsNonPositiveAndReportsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/dolares":
			_, _ = w.Write([]byte(`[{"moneda":"USD","fuente":"oficial","promedio":0},{"moneda":"USD","fuente":"paralelo","promedio":-1}]`))
		case "/v1/euros":
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer srv.Close()

	client := dolarapi.New(srv.Client(), srv.URL)
	_, err := client.Fetch(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "502")
}
