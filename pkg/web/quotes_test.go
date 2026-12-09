package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func withMarketServer(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	previousAwesome, previousYahoo, previousGecko := AwesomeQuotesURL, YahooChartURL, CoinGeckoURL
	AwesomeQuotesURL, YahooChartURL, CoinGeckoURL = server.URL+"/awesome/", server.URL+"/yahoo/", server.URL+"/gecko"
	t.Cleanup(func() {
		AwesomeQuotesURL, YahooChartURL, CoinGeckoURL = previousAwesome, previousYahoo, previousGecko
		server.Close()
	})
}

func TestFetchMercadoShowsDollarBitcoinAndIbovespa(t *testing.T) {
	withMarketServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/awesome/USD-BRL,BTC-BRL":
			w.Write([]byte(`{"USDBRL":{"bid":"5.6925","pctChange":"-0.322188"},"BTCBRL":{"bid":"283701.4","pctChange":"3.284"}}`))
		case "/yahoo/^BVSP":
			w.Write([]byte(`{"chart":{"result":[{"meta":{"regularMarketPrice":167997.22,"chartPreviousClose":167726.17}}]}}`))
		default:
			http.NotFound(w, r)
		}
	})
	text, err := FetchMercado(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"• *Dólar*: R$ 5,69 (▼ 0,32%)", "• *Bitcoin*: R$ 283.701 (▲ 3,28%)", "• *Ibovespa*: 167.997 pts (▲ 0,16%)"} {
		if !strings.Contains(text, want) {
			t.Errorf("faltou %q em:\n%s", want, text)
		}
	}
}

func TestFetchMercadoKeepsAvailableQuotes(t *testing.T) {
	withMarketServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/awesome/USD-BRL,BTC-BRL" {
			w.Write([]byte(`{"USDBRL":{"bid":"5.70","pctChange":"0.1"}}`))
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	text, err := FetchMercado(context.Background())
	if err != nil || !strings.Contains(text, "*Dólar*: R$ 5,70") || !strings.Contains(text, "*Ibovespa*: indisponível agora") {
		t.Fatal(text, err)
	}
	withMarketServer(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
	if _, err := FetchMercado(context.Background()); err == nil {
		t.Fatal("todas as fontes falharam e não houve erro")
	}
}

// In production the AwesomeAPI free tier answers 429 to Vercel's shared IPs:
// the dollar comes from Yahoo and bitcoin from CoinGecko, or from Yahoo's
// BTC-USD converted with the dollar when CoinGecko is also unavailable.
func TestFetchMercadoBitcoinFallbacks(t *testing.T) {
	for _, gecko := range []bool{true, false} {
		withMarketServer(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasPrefix(r.URL.Path, "/awesome/"):
				w.WriteHeader(http.StatusTooManyRequests)
			case r.URL.Path == "/gecko" && gecko:
				w.Write([]byte(`{"bitcoin":{"brl":287101,"brl_24h_change":6.755}}`))
			case r.URL.Path == "/yahoo/USDBRL=X":
				w.Write([]byte(`{"chart":{"result":[{"meta":{"regularMarketPrice":5.5,"regularMarketChangePercent":-0.1}}]}}`))
			case r.URL.Path == "/yahoo/BTC-USD":
				w.Write([]byte(`{"chart":{"result":[{"meta":{"regularMarketPrice":50000,"regularMarketChangePercent":2}}]}}`))
			default:
				w.WriteHeader(http.StatusServiceUnavailable)
			}
		})
		text, err := FetchMercado(context.Background())
		want := "• *Bitcoin*: R$ 275.000 (▲ 2,00%)"
		if gecko {
			want = "• *Bitcoin*: R$ 287.101 (▲ 6,75%)"
		}
		if err != nil || !strings.Contains(text, want) || !strings.Contains(text, "*Dólar*: R$ 5,50") {
			t.Fatalf("coingecko=%v:\n%s (%v)", gecko, text, err)
		}
	}
}

func TestFormatBR(t *testing.T) {
	for value, want := range map[float64]string{5.6925: "5,69", 283701.4: "283.701", 1234567.891: "1.234.567,89", 999: "999"} {
		decimals := 2
		if want == "283.701" || want == "999" {
			decimals = 0
		}
		if got := formatBR(value, decimals); got != want {
			t.Errorf("%v => %s, esperado %s", value, got, want)
		}
	}
}
