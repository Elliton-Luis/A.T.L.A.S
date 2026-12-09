package web

import (
	"context"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// News links must point to the original article. Google News RSS only offers
// its own redirect URLs, so topics come from Bing News RSS (the original URL
// travels in the feed's own "url" parameter) and headlines from publishers.

// BingNewsURL is replaceable in tests.
var BingNewsURL = "https://www.bing.com/news/search"

// TopNewsFeeds are national publishers whose RSS links are the articles.
var TopNewsFeeds = []struct{ Name, URL string }{
	{"g1", "https://g1.globo.com/rss/g1/"},
	{"Agência Brasil", "https://agenciabrasil.ebc.com.br/rss/ultimasnoticias/feed.xml"},
}

type NewsResult struct {
	Title  string
	Link   string
	Date   string
	Source string
	at     time.Time
}

type newsFeed struct {
	Items []struct {
		Title   string `xml:"title"`
		Link    string `xml:"link"`
		PubDate string `xml:"pubDate"`
		Source  string `xml:"Source"`
	} `xml:"channel>item"`
}

func fetchFeed(ctx context.Context, feedURL string) (*newsFeed, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("erro ao buscar notícias: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status ao buscar notícias: %d", resp.StatusCode)
	}
	var feed newsFeed
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&feed); err != nil {
		return nil, fmt.Errorf("decode rss: %w", err)
	}
	return &feed, nil
}

// originalLink unwraps aggregator redirects whose target is in a parameter.
func originalLink(link string) string {
	link = strings.TrimSpace(link)
	u, err := url.Parse(link)
	if err != nil {
		return link
	}
	if strings.HasSuffix(u.Host, "bing.com") {
		if target := u.Query().Get("url"); strings.HasPrefix(target, "http") {
			return target
		}
	}
	if strings.HasSuffix(u.Host, "redir.folha.com.br") {
		if _, target, ok := strings.Cut(link, "*"); ok && strings.HasPrefix(target, "http") {
			return target
		}
	}
	return link
}

func parseNewsDate(value string) time.Time {
	for _, layout := range []string{time.RFC1123, time.RFC1123Z, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST"} {
		if at, err := time.Parse(layout, strings.TrimSpace(value)); err == nil {
			return at
		}
	}
	return time.Time{}
}

func newsItems(feed *newsFeed, source string) []NewsResult {
	var out []NewsResult
	for _, item := range feed.Items {
		title := cleanHTML(html.UnescapeString(item.Title))
		link := originalLink(item.Link)
		if title == "" || !strings.HasPrefix(link, "http") {
			continue
		}
		name := strings.TrimSpace(item.Source)
		if name == "" {
			name = source
		}
		out = append(out, NewsResult{Title: title, Link: link, Date: item.PubDate, Source: name, at: parseNewsDate(item.PubDate)})
	}
	return out
}

// SearchNews returns recent articles about a topic, newest first, preferring
// the last 48 hours, each with its original link.
func SearchNews(ctx context.Context, query string, maxItems int) ([]NewsResult, error) {
	if maxItems <= 0 {
		maxItems = 5
	}
	params := url.Values{"q": {query}, "format": {"rss"}, "cc": {"BR"}, "setlang": {"pt-BR"}}
	feed, err := fetchFeed(ctx, BingNewsURL+"?"+params.Encode())
	if err != nil {
		return nil, err
	}
	items := newsItems(feed, "")
	sort.SliceStable(items, func(i, j int) bool { return items[i].at.After(items[j].at) })
	cutoff := time.Now().Add(-48 * time.Hour)
	var recent []NewsResult
	for _, item := range items {
		if item.at.IsZero() || item.at.After(cutoff) {
			recent = append(recent, item)
		}
	}
	if len(recent) < 2 {
		recent = items
	}
	if len(recent) > maxItems {
		recent = recent[:maxItems]
	}
	return recent, nil
}

// TopNews interleaves the latest headlines of national publishers.
func TopNews(ctx context.Context, maxItems int) ([]NewsResult, error) {
	if maxItems <= 0 {
		maxItems = 6
	}
	var lists [][]NewsResult
	var lastErr error
	for _, source := range TopNewsFeeds {
		feed, err := fetchFeed(ctx, source.URL)
		if err != nil {
			lastErr = err
			continue
		}
		lists = append(lists, newsItems(feed, source.Name))
	}
	if len(lists) == 0 {
		return nil, lastErr
	}
	var out []NewsResult
	for i := 0; len(out) < maxItems; i++ {
		added := false
		for _, list := range lists {
			if i < len(list) && len(out) < maxItems {
				out = append(out, list[i])
				added = true
			}
		}
		if !added {
			break
		}
	}
	return out, nil
}

func cleanHTML(s string) string {
	s = strings.ReplaceAll(s, "&quot;", "\"")
	s = strings.ReplaceAll(s, "&amp;", "&")
	s = strings.ReplaceAll(s, "&#39;", "'")
	return strings.TrimSpace(s)
}
