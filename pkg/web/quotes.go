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

// Market quotes: dollar and bitcoin from AwesomeAPI (free, no key) in one
// request, since its free tier limits requests per IP and Vercel shares IPs.
// Fallbacks: Yahoo Finance for the dollar, CoinGecko and then Yahoo's
// BTC-USD times the dollar for bitcoin (Yahoo has no BTC-BRL). Ibovespa only
// exists on Yahoo. One failing source never hides the other quotes.
var (
	AwesomeQuotesURL = "https://economia.awesomeapi.com.br/json/last/"
	YahooChartURL    = "https://query1.finance.yahoo.com/v8/finance/chart/"
	CoinGeckoURL     = "https://api.coingecko.com/api/v3/simple/price"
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

type awesomeBody map[string]struct {
	Bid       string `json:"bid"`
	PctChange string `json:"pctChange"`
}

func awesomeQuotes(ctx context.Context, pairs string) (awesomeBody, error) {
	var body awesomeBody
	err := getJSON(ctx, AwesomeQuotesURL+pairs, &body)
	return body, err
}

func awesomeQuote(body awesomeBody, pair string) (marketQuote, error) {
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

func coinGeckoBitcoin(ctx context.Context) (marketQuote, error) {
	var body struct {
		Bitcoin struct {
			BRL    float64 `json:"brl"`
			Change float64 `json:"brl_24h_change"`
		} `json:"bitcoin"`
	}
	if err := getJSON(ctx, CoinGeckoURL+"?ids=bitcoin&vs_currencies=brl&include_24hr_change=true", &body); err != nil {
		return marketQuote{}, err
	}
	if body.Bitcoin.BRL <= 0 {
		return marketQuote{}, errors.New("cotação ausente")
	}
	return marketQuote{price: body.Bitcoin.BRL, change: body.Bitcoin.Change}, nil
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
	awesome := sync.OnceValues(func() (awesomeBody, error) { return awesomeQuotes(ctx, "USD-BRL,BTC-BRL") })
	fromAwesome := func(pair string) (marketQuote, error) {
		body, err := awesome()
		if err != nil {
			return marketQuote{}, err
		}
		return awesomeQuote(body, pair)
	}
	dollar := sync.OnceValues(func() (marketQuote, error) {
		if quote, err := fromAwesome("USD-BRL"); err == nil {
			return quote, nil
		}
		return yahooQuote(ctx, "USDBRL=X")
	})
	bitcoin := func() (marketQuote, error) {
		if quote, err := fromAwesome("BTC-BRL"); err == nil {
			return quote, nil
		}
		if quote, err := coinGeckoBitcoin(ctx); err == nil {
			return quote, nil
		}
		usd, err := yahooQuote(ctx, "BTC-USD")
		if err != nil {
			return marketQuote{}, err
		}
		rate, err := dollar()
		if err != nil {
			return marketQuote{}, err
		}
		return marketQuote{price: usd.price * rate.price, change: usd.change}, nil
	}
	lines := []line{
		{"Dólar", "R$ ", 2, dollar},
		{"Bitcoin", "R$ ", 0, bitcoin},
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
