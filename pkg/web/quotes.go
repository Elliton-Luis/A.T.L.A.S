package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Market quotes: dollar and bitcoin from AwesomeAPI (free, no key) with the
// Yahoo Finance chart endpoint as fallback; Ibovespa only exists there. Each
// quote is fetched independently so one failing source never hides the rest.
var (
	AwesomeQuotesURL = "https://economia.awesomeapi.com.br/json/last/"
	YahooChartURL    = "https://query1.finance.yahoo.com/v8/finance/chart/"
)

type marketQuote struct {
	price, change float64
}

func getJSON(ctx context.Context, target string, into any) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; ATLAS/1.0)")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(into)
}

func awesomeQuote(ctx context.Context, pair string) (marketQuote, error) {
	var body map[string]struct {
		Bid       string `json:"bid"`
		PctChange string `json:"pctChange"`
	}
	if err := getJSON(ctx, AwesomeQuotesURL+pair, &body); err != nil {
		return marketQuote{}, err
	}
	item, ok := body[strings.ReplaceAll(pair, "-", "")]
	if !ok {
		return marketQuote{}, errors.New("par ausente")
	}
	price, err := strconv.ParseFloat(item.Bid, 64)
	if err != nil || price <= 0 {
		return marketQuote{}, errors.New("preço inválido")
	}
	change, _ := strconv.ParseFloat(item.PctChange, 64)
	return marketQuote{price: price, change: change}, nil
}

func yahooQuote(ctx context.Context, symbol string) (marketQuote, error) {
	var body struct {
		Chart struct {
			Result []struct {
				Meta struct {
					Price         float64  `json:"regularMarketPrice"`
					ChangePercent *float64 `json:"regularMarketChangePercent"`
					PreviousClose float64  `json:"chartPreviousClose"`
				} `json:"meta"`
			} `json:"result"`
		} `json:"chart"`
	}
	if err := getJSON(ctx, YahooChartURL+url.PathEscape(symbol)+"?range=1d&interval=1d", &body); err != nil {
		return marketQuote{}, err
	}
	if len(body.Chart.Result) == 0 || body.Chart.Result[0].Meta.Price <= 0 {
		return marketQuote{}, errors.New("cotação ausente")
	}
	meta := body.Chart.Result[0].Meta
	quote := marketQuote{price: meta.Price}
	if meta.ChangePercent != nil {
		quote.change = *meta.ChangePercent
	} else if meta.PreviousClose > 0 {
		quote.change = (meta.Price/meta.PreviousClose - 1) * 100
	}
	return quote, nil
}

// formatBR writes 283701.5 as "283.701,50" (decimals digits after the comma).
func formatBR(value float64, decimals int) string {
	text := strconv.FormatFloat(math.Abs(value), 'f', decimals, 64)
	whole, fraction, _ := strings.Cut(text, ".")
	var grouped strings.Builder
	for i, digit := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			grouped.WriteByte('.')
		}
		grouped.WriteRune(digit)
	}
	out := grouped.String()
	if fraction != "" {
		out += "," + fraction
	}
	if value < 0 {
		out = "-" + out
	}
	return out
}

func changeText(change float64) string {
	arrow := "▲"
	if change < 0 {
		arrow = "▼"
	}
	return fmt.Sprintf("%s %s%%", arrow, formatBR(math.Abs(change), 2))
}

// FetchMercado returns one line per quote: dollar, bitcoin and Ibovespa.
func FetchMercado(ctx context.Context) (string, error) {
	type line struct {
		label, unit string
		decimals    int
		fetch       func() (marketQuote, error)
	}
	withFallback := func(pair, symbol string) func() (marketQuote, error) {
		return func() (marketQuote, error) {
			if quote, err := awesomeQuote(ctx, pair); err == nil {
				return quote, nil
			}
			return yahooQuote(ctx, symbol)
		}
	}
	lines := []line{
		{"Dólar", "R$ ", 2, withFallback("USD-BRL", "USDBRL=X")},
		{"Bitcoin", "R$ ", 0, withFallback("BTC-BRL", "BTC-BRL")},
		{"Ibovespa", "", 0, func() (marketQuote, error) { return yahooQuote(ctx, "^BVSP") }},
	}
	out := make([]string, len(lines))
	failures := 0
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i, item := range lines {
		wg.Add(1)
		go func(i int, item line) {
			defer wg.Done()
			quote, err := item.fetch()
			if err != nil {
				mu.Lock()
				failures++
				mu.Unlock()
				out[i] = fmt.Sprintf("• *%s*: indisponível agora", item.label)
				return
			}
			value := item.unit + formatBR(quote.price, item.decimals)
			if item.unit == "" {
				value += " pts"
			}
			out[i] = fmt.Sprintf("• *%s*: %s (%s)", item.label, value, changeText(quote.change))
		}(i, item)
	}
	wg.Wait()
	if failures == len(lines) {
		return "", errors.New("cotações indisponíveis")
	}
	return strings.Join(out, "\n") + "\n\n_Variação em relação ao fechamento anterior._", nil
}
