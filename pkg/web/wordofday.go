package web

import (
	"context"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// PalavraDoDiaURL is the Priberam "Palavra do Dia" RSS feed: a structured,
// stable source, unlike scraping a page layout.
var PalavraDoDiaURL = "https://dicionario.priberam.org/DoDiaRSS.aspx"

type wordFeed struct {
	Items []struct {
		Title       string `xml:"title"`
		Link        string `xml:"link"`
		Description string `xml:"description"`
	} `xml:"channel>item"`
}

var (
	wordSyllables  = regexp.MustCompile(`(?s)class="titpalavra">(.*?)</span>`)
	wordCategory   = regexp.MustCompile(`(?s)dp-categoria[^"]*">(.*?)</span>`)
	wordDefinition = regexp.MustCompile(`(?s)dp-definicao-linha">(.*?)</div>`)
	wordOrigin     = regexp.MustCompile(`(?s)Origem:.*?class="[^"]*def[^"]*">(.*?)</span>\s*</div>`)
	htmlTag        = regexp.MustCompile(`<[^>]+>`)
	htmlSpaces     = regexp.MustCompile(`\s+`)
)

func plainText(fragment string) string {
	text := html.UnescapeString(htmlTag.ReplaceAllString(fragment, " "))
	text = htmlSpaces.ReplaceAllString(text, " ")
	text = strings.ReplaceAll(text, " ,", ",")
	text = strings.ReplaceAll(text, " .", ".")
	return strings.TrimSpace(text)
}

// FetchPalavraDoDia returns today's Portuguese word with syllables, word
// class, up to three definitions and etymology.
func FetchPalavraDoDia(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, PalavraDoDiaURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; ATLAS/1.0)")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("palavra do dia: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("palavra do dia: HTTP %d", resp.StatusCode)
	}
	var feed wordFeed
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&feed); err != nil {
		return "", fmt.Errorf("palavra do dia: feed inválido: %w", err)
	}
	if len(feed.Items) == 0 || strings.TrimSpace(feed.Items[0].Title) == "" {
		return "", fmt.Errorf("palavra do dia: feed vazio")
	}
	item := feed.Items[0]
	body := item.Description
	var out strings.Builder
	fmt.Fprintf(&out, "*%s*", strings.TrimSpace(item.Title))
	if m := wordSyllables.FindStringSubmatch(body); m != nil {
		fmt.Fprintf(&out, " (%s)", plainText(m[1]))
	}
	if m := wordCategory.FindStringSubmatch(body); m != nil {
		fmt.Fprintf(&out, " — _%s_", plainText(m[1]))
	}
	definitions := wordDefinition.FindAllStringSubmatch(body, 3)
	for i, m := range definitions {
		if text := plainText(m[1]); text != "" {
			fmt.Fprintf(&out, "\n%d. %s", i+1, text)
		}
	}
	if len(definitions) == 0 {
		return "", fmt.Errorf("palavra do dia: definição ausente para %s", item.Title)
	}
	if m := wordOrigin.FindStringSubmatch(body); m != nil {
		fmt.Fprintf(&out, "\nOrigem: %s", plainText(m[1]))
	}
	if link := strings.TrimSpace(item.Link); link != "" {
		fmt.Fprintf(&out, "\n%s", link)
	}
	return out.String(), nil
}
