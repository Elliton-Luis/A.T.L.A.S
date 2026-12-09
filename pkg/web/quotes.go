package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// QuotesURL is the AwesomeAPI endpoint (free, no key) for currency quotes.
var QuotesURL = "https://economia.awesomeapi.com.br/json/last/USD-BRL"

type quote struct {
	Bid        string `json:"bid"`
	High       string `json:"high"`
	Low        string `json:"low"`
	PctChange  string `json:"pctChange"`
	CreateDate string `json:"create_date"`
}

func brl(value string) string {
	n, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return value
	}
	return "R$ " + strings.Replace(strconv.FormatFloat(n, 'f', 4, 64), ".", ",", 1)
}

// FetchDolar returns the US dollar quote in reais with daily range and change.
func FetchDolar(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, QuotesURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; ATLAS/1.0)")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("cotação: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("cotação: HTTP %d", resp.StatusCode)
	}
	var quotes map[string]quote
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&quotes); err != nil {
		return "", fmt.Errorf("cotação: resposta inválida: %w", err)
	}
	usd, ok := quotes["USDBRL"]
	if !ok || usd.Bid == "" {
		return "", fmt.Errorf("cotação: dólar ausente")
	}
	change := usd.PctChange
	if n, err := strconv.ParseFloat(change, 64); err == nil {
		sign := "▲"
		if n < 0 {
			sign = "▼"
		}
		change = fmt.Sprintf("%s %s%%", sign, strings.Replace(strconv.FormatFloat(n, 'f', 2, 64), ".", ",", 1))
	}
	text := fmt.Sprintf("*%s* (%s no dia)\nMáxima %s · mínima %s", brl(usd.Bid), change, brl(usd.High), brl(usd.Low))
	if usd.CreateDate != "" {
		text += "\nAtualizado em " + usd.CreateDate
	}
	return text, nil
}
