package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchDolarFormatsQuote(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"USDBRL":{"high":"5.7967","low":"5.6825","pctChange":"-0.413207","bid":"5.7107","create_date":"2026-12-08 19:58:55"}}`))
	}))
	defer server.Close()
	previous := QuotesURL
	QuotesURL = server.URL
	defer func() { QuotesURL = previous }()
	text, err := FetchDolar(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"*R$ 5,7107* (▼ -0,41% no dia)", "Máxima R$ 5,7967 · mínima R$ 5,6825", "2026-12-08 19:58:55"} {
		if !strings.Contains(text, want) {
			t.Errorf("faltou %q em %q", want, text)
		}
	}
}
