package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestFetchPalavraDoDiaParsesPriberamFeed(t *testing.T) {
	feed, err := os.ReadFile("testdata/palavra_do_dia.xml")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
		w.Write(feed)
	}))
	defer server.Close()
	previous := PalavraDoDiaURL
	PalavraDoDiaURL = server.URL
	defer func() { PalavraDoDiaURL = previous }()

	text, err := FetchPalavraDoDia(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"*intexto*", "(in·tex·to)", "_adjectivo_", "1. Que está entrelaçado ou entretecido com outro. = ENTREMEADO, INTERTEXTO", "Origem: latim intextus", "https://dicionario.priberam.org/intexto"} {
		if !strings.Contains(text, want) {
			t.Errorf("faltou %q em:\n%s", want, text)
		}
	}
	if strings.Contains(text, "<") || strings.Contains(text, "&lt;") {
		t.Fatalf("HTML restante:\n%s", text)
	}
}
