package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNewsUsesOriginalArticleLinks(t *testing.T) {
	recent := time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC1123)
	older := time.Now().Add(-5 * time.Hour).UTC().Format(time.RFC1123)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bing":
			if r.URL.Query().Get("q") != "vaticano" || r.URL.Query().Get("format") != "rss" {
				t.Errorf("consulta inesperada: %s", r.URL.RawQuery)
			}
			w.Write([]byte(`<rss xmlns:News="https://www.bing.com/news/search?q=vaticano&amp;format=rss"><channel>
<item><title>Antiga</title><link>http://www.bing.com/news/apiclick.aspx?ref=FexRss&amp;url=https%3a%2f%2fexemplo.com%2fantiga&amp;mkt=pt-br</link><pubDate>` + older + `</pubDate><News:Source>Exemplo</News:Source></item>
<item><title>Papa visita a 9&#170; Mostra</title><link>http://www.bing.com/news/apiclick.aspx?ref=FexRss&amp;url=https%3a%2f%2fwww.vaticannews.va%2fpt%2fpapa.html&amp;mkt=pt-br</link><pubDate>` + recent + `</pubDate><News:Source>Vatican News</News:Source></item>
</channel></rss>`))
		case "/a", "/b":
			name := strings.TrimPrefix(r.URL.Path, "/")
			w.Write([]byte(`<rss><channel><item><title>` + name + `1</title><link>https://` + name + `.com/1</link></item><item><title>` + name + `2</title><link>https://` + name + `.com/2</link></item></channel></rss>`))
		}
	}))
	defer server.Close()
	previousBing, previousFeeds := BingNewsURL, TopNewsFeeds
	BingNewsURL = server.URL + "/bing"
	TopNewsFeeds = []struct{ Name, URL string }{{"A", server.URL + "/a"}, {"B", server.URL + "/b"}}
	defer func() { BingNewsURL, TopNewsFeeds = previousBing, previousFeeds }()

	news, err := SearchNews(context.Background(), "vaticano", 5)
	if err != nil || len(news) != 2 {
		t.Fatal(news, err)
	}
	if news[0].Link != "https://www.vaticannews.va/pt/papa.html" || news[0].Source != "Vatican News" || news[0].Title != "Papa visita a 9ª Mostra" {
		t.Fatalf("%+v", news[0])
	}
	top, err := TopNews(context.Background(), 3)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, item := range top {
		got = append(got, item.Source+":"+item.Link)
	}
	if strings.Join(got, ",") != "A:https://a.com/1,B:https://b.com/1,A:https://a.com/2" {
		t.Fatal(got)
	}
}
