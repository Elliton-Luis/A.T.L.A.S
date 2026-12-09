// Package pages renders private, link-signed HTML pages served by the app
// itself (no git push): the bot sends the link, the page is built on request
// from the snapshot stored in the database.
package pages

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const DefaultBaseURL = "https://a-t-l-a-s.vercel.app"

type Section struct {
	Title string `json:"titulo"`
	Body  string `json:"corpo"`
}

// BaseURL returns the public address, ignoring local development values.
func BaseURL(public string) string {
	public = strings.TrimSuffix(strings.TrimSpace(public), "/")
	if public == "" || strings.Contains(public, "localhost") || strings.Contains(public, "loca.lt") || strings.Contains(public, "127.0.0.1") {
		return DefaultBaseURL
	}
	return public
}

// Signature authorizes one page: an HMAC of its kind and date.
func Signature(secret, kind, date string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("atlas-page:" + kind + ":" + date))
	return hex.EncodeToString(mac.Sum(nil))[:32]
}

func ValidSignature(secret, kind, date, signature string) bool {
	if secret == "" || signature == "" {
		return false
	}
	return hmac.Equal([]byte(Signature(secret, kind, date)), []byte(signature))
}

// BriefingLink is empty when no secret is configured: pages stay disabled.
func BriefingLink(public, secret, date string) string {
	if strings.TrimSpace(secret) == "" {
		return ""
	}
	return fmt.Sprintf("%s/briefing/%s?k=%s", BaseURL(public), date, Signature(secret, "briefing", date))
}

var (
	urlPattern    = regexp.MustCompile(`https?://[^\s<>"]+`)
	urlOnly       = regexp.MustCompile(`^https?://\S+$`)
	mdLink        = regexp.MustCompile(`\[([^\]\n]+)\]\((https?://[^)\s]+)\)`)
	mdLinkOnly    = regexp.MustCompile(`^(?:\S+\s+)?\[([^\]\n]+)\]\((https?://[^)\s]+)\)$`)
	doubleBold    = regexp.MustCompile(`\*\*([^*\n]+)\*\*`)
	boldPattern   = regexp.MustCompile(`\*([^*\n]+)\*`)
	italicPattern = regexp.MustCompile(`(^|[\s(])_([^_\n]+)_`)
	bulletPattern = regexp.MustCompile(`^(?:[•\-–]|\d+\.)\s+`)
	headerOnly    = regexp.MustCompile(`^\*[^*]+\*$`)
	// "📜 *1ª Leitura (Is 40,25-31)*": an optional emoji, then bold only.
	headingLine = regexp.MustCompile(`^(?:[^\p{L}\p{N}\s*_]+\s*)?\*[^*]+\*:?$`)
	// Liturgy texts glue verse numbers to words ("26Levantai").
	versePattern = regexp.MustCompile(`(^|[\s.;:!?,”"»’])(\d{1,3})([\p{Lu}″“"«‘])`)
	// Lowercase continuations only after a clause break ("; 29ele"), so "às 10h" stays.
	verseLower  = regexp.MustCompile(`([;,:]\s)(\d{1,3})(\p{Ll}{2,})`)
	sentenceEnd = regexp.MustCompile(`[.!?…][”"»’]?\s+`)
)

func goLink(target, label string) string {
	return fmt.Sprintf(`<a class="go" href="%s" rel="noopener noreferrer" target="_blank">%s ↗</a>`, html.EscapeString(target), html.EscapeString(label))
}

// inline converts Telegram Markdown (*bold*, _italic_, [text](url)) and URLs.
// A line that is only a link becomes a short "Abrir em <site>" button.
func inline(line string) string {
	if urlOnly.MatchString(line) {
		if u, err := url.Parse(line); err == nil && u.Host != "" {
			return goLink(line, "Abrir em "+strings.TrimPrefix(u.Host, "www."))
		}
	}
	if m := mdLinkOnly.FindStringSubmatch(line); m != nil {
		return goLink(m[2], m[1])
	}
	var out strings.Builder
	last := 0
	for _, m := range urlPattern.FindAllStringIndex(line, -1) {
		if m[0] < last {
			continue
		}
		// A Markdown link around this URL: "[text](" precedes it.
		if md := mdLink.FindStringSubmatchIndex(line[last:]); md != nil && last+md[4] == m[0] {
			out.WriteString(emphasis(line[last : last+md[0]]))
			target := line[last+md[4] : last+md[5]]
			fmt.Fprintf(&out, `<a href="%s" rel="noopener noreferrer" target="_blank">%s</a>`, html.EscapeString(target), emphasis(line[last+md[2]:last+md[3]]))
			last += md[1]
			continue
		}
		out.WriteString(emphasis(line[last:m[0]]))
		link := strings.TrimRight(line[m[0]:m[1]], ".,;)")
		escaped := html.EscapeString(link)
		display := escaped
		if len([]rune(link)) > 60 {
			display = html.EscapeString(string([]rune(link)[:57])) + "…"
		}
		fmt.Fprintf(&out, `<a href="%s" rel="noopener noreferrer" target="_blank">%s</a>`, escaped, display)
		out.WriteString(html.EscapeString(line[m[0]+len(link) : m[1]]))
		last = m[1]
	}
	out.WriteString(emphasis(line[last:]))
	return out.String()
}

func emphasis(text string) string {
	text = html.EscapeString(doubleBold.ReplaceAllString(text, "*$1*"))
	text = boldPattern.ReplaceAllString(text, "<strong>$1</strong>")
	text = italicPattern.ReplaceAllString(text, "$1<em>$2</em>")
	text = versePattern.ReplaceAllString(text, "$1<sup>$2</sup>$3")
	return verseLower.ReplaceAllString(text, "$1<sup>$2</sup>$3")
}

// paragraphs splits a long block (a whole reading) every few sentences.
func paragraphs(line string) []string {
	if len([]rune(line)) < 420 {
		return []string{line}
	}
	var out []string
	start, sentences := 0, 0
	for _, m := range sentenceEnd.FindAllStringIndex(line, -1) {
		sentences++
		if sentences >= 3 && m[1]-start > 240 {
			out = append(out, strings.TrimSpace(line[start:m[1]]))
			start, sentences = m[1], 0
		}
	}
	if rest := strings.TrimSpace(line[start:]); rest != "" {
		out = append(out, rest)
	}
	return out
}

// bodyHTML turns a section's chat text into headings, paragraphs and lists.
// Each line is its own block: chat text uses line breaks as structure.
func bodyHTML(body string) string {
	var out strings.Builder
	inList, inItalic := false, false
	closeList := func() {
		if inList {
			out.WriteString("</ul>")
			inList = false
		}
	}
	for _, raw := range strings.Split(strings.ReplaceAll(body, "\r", ""), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			closeList()
			continue
		}
		// Italic spanning lines ("_– verso\n– verso_"): style each line.
		italic := inItalic
		if !inItalic && strings.HasPrefix(line, "_") && strings.Count(line, "_")%2 == 1 {
			line, italic, inItalic = strings.TrimPrefix(line, "_"), true, true
		}
		if inItalic && strings.HasSuffix(line, "_") && strings.Count(line, "_")%2 == 1 {
			line, inItalic = strings.TrimSuffix(line, "_"), false
		}
		wrap := func(s string) string {
			if italic {
				return "<em>" + s + "</em>"
			}
			return s
		}
		switch {
		case headingLine.MatchString(line) && !italic:
			closeList()
			out.WriteString(`<h3>` + inline(line) + `</h3>`)
		case bulletPattern.MatchString(line):
			if !inList {
				out.WriteString("<ul>")
				inList = true
			}
			out.WriteString(`<li><span class="li">` + wrap(inline(bulletPattern.ReplaceAllString(line, ""))) + "</span></li>")
		case inList:
			// Continuation lines (source and date, link) belong to the item.
			s := strings.TrimSuffix(out.String(), "</li>")
			out.Reset()
			out.WriteString(s + `<span class="meta">` + wrap(inline(line)) + "</span></li>")
		default:
			for _, part := range paragraphs(line) {
				out.WriteString("<p>" + wrap(inline(part)) + "</p>")
			}
		}
	}
	closeList()
	return out.String()
}

var weekdays = []string{"domingo", "segunda-feira", "terça-feira", "quarta-feira", "quinta-feira", "sexta-feira", "sábado"}
var months = []string{"janeiro", "fevereiro", "março", "abril", "maio", "junho", "julho", "agosto", "setembro", "outubro", "novembro", "dezembro"}

// preview is a one-line hint shown on a closed accordion.
func preview(body string) string {
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		line = strings.TrimSpace(bulletPattern.ReplaceAllString(strings.TrimSpace(line), ""))
		// A bold-only line is a heading ("*Síntese das manchetes*"): prefer the text under it.
		if headerOnly.MatchString(line) && i+1 < len(lines) && strings.TrimSpace(lines[i+1]) != "" {
			continue
		}
		line = strings.NewReplacer("*", "", "_", "").Replace(line)
		if line == "" || urlOnly.MatchString(line) {
			continue
		}
		if runes := []rune(line); len(runes) > 110 {
			line = string(runes[:107]) + "…"
		}
		return line
	}
	return ""
}

// RenderOptions control the page state; links keep the signed query.
type RenderOptions struct {
	OpenAll bool
	// Signature is repeated in the "abrir/fechar tudo" links (no scripts).
	Signature string
}

// RenderBriefing builds a self-contained page with one accordion per section.
// Sections start closed so the reader picks what to open; no JavaScript.
func RenderBriefing(day time.Time, sections []Section, options RenderOptions) []byte {
	var items strings.Builder
	open := ""
	if options.OpenAll {
		open = " open"
	}
	for i, section := range sections {
		title := html.EscapeString(strings.Trim(section.Title, "* "))
		hint := html.EscapeString(preview(section.Body))
		fmt.Fprintf(&items, `<details id="s%d"%s><summary><span class="t">%s</span><span class="h">%s</span></summary><div class="b">%s</div></details>`, i+1, open, title, hint, bodyHTML(section.Body))
	}
	query := "?k=" + html.EscapeString(options.Signature)
	toggle := fmt.Sprintf(`<a href="%s&amp;abrir=1">Abrir tudo</a>`, query)
	if options.OpenAll {
		toggle = fmt.Sprintf(`<a href="%s">Fechar tudo</a>`, query)
	}
	when := fmt.Sprintf("%s, %d de %s de %d", weekdays[day.Weekday()], day.Day(), months[day.Month()-1], day.Year())
	count := fmt.Sprintf("%d seções", len(sections))
	if len(sections) == 1 {
		count = "1 seção"
	}
	return []byte(fmt.Sprintf(pageTemplate, html.EscapeString(day.Format("02/01/2006")), html.EscapeString(when), count, toggle, items.String()))
}

const pageTemplate = `<!DOCTYPE html>
<html lang="pt-BR">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow">
<meta name="referrer" content="no-referrer">
<title>Briefing %s · ATLAS</title>
<style>
:root{--bg:#f4f3ef;--card:#fff;--ink:#1c1c1a;--muted:#6f6d66;--line:#e2e0d8;--accent:#2f5d50;--soft:#eef3f0}
@media (prefers-color-scheme:dark){:root{--bg:#121211;--card:#1c1c1a;--ink:#ecebe6;--muted:#9d9b94;--line:#2c2c29;--accent:#8fc1ae;--soft:#1f2a26}}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--ink);font:16px/1.6 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;-webkit-font-smoothing:antialiased}
.wrap{max-width:720px;margin:0 auto;padding:32px 16px 48px}
.kicker{font-weight:600;font-size:12px;letter-spacing:.12em;text-transform:uppercase;color:var(--accent)}
h1{font:600 28px/1.25 Georgia,"Times New Roman",serif;margin:8px 0 6px}
.bar{display:flex;justify-content:space-between;align-items:center;gap:12px;color:var(--muted);font-size:14px;margin:0 0 18px}
.bar a{color:var(--accent);text-decoration:none;font-weight:600;white-space:nowrap}
details{background:var(--card);border:1px solid var(--line);border-radius:14px;margin:10px 0;overflow:hidden;scroll-margin-top:12px}
details[open]{border-color:var(--accent)}
summary{list-style:none;cursor:pointer;padding:16px 48px 16px 18px;position:relative;display:block}
summary::-webkit-details-marker{display:none}
summary::after{content:"";position:absolute;right:20px;top:50%%;width:9px;height:9px;border-right:2px solid var(--muted);border-bottom:2px solid var(--muted);transform:translateY(-70%%) rotate(45deg);transition:transform .2s}
details[open] summary::after{transform:translateY(-30%%) rotate(-135deg)}
summary:hover{background:var(--soft)}
summary:focus-visible{outline:2px solid var(--accent);outline-offset:-2px}
.t{display:block;font-weight:600;font-size:16px}
.h{display:block;color:var(--muted);font-size:14px;margin-top:2px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
details[open] .h{display:none}
.b{padding:6px 20px 20px;border-top:1px solid var(--line);font-size:17px;line-height:1.75}
.b p{margin:0 0 14px;max-width:64ch}
.b h3{font-size:13px;font-weight:700;letter-spacing:.06em;text-transform:uppercase;color:var(--accent);margin:22px 0 8px}
.b h3:first-child{margin-top:14px}
.b ul{list-style:none;margin:12px 0;padding:0}
.b li{padding:12px 0;border-bottom:1px solid var(--line)}
.b li:last-child{border-bottom:0}
.b .li{display:block;font-weight:500}
.b .meta{display:block;color:var(--muted);font-size:14px;margin-top:4px}
.b .meta a.go{color:var(--accent)}
.b em{color:var(--muted)}
sup{font-size:11px;color:var(--accent);font-weight:600;margin-right:2px;vertical-align:4px;line-height:0}
a{color:var(--accent);overflow-wrap:anywhere}
a.go{display:inline-block;font-size:14px;font-weight:600;text-decoration:none;margin-top:2px}
strong{font-weight:600}
footer{color:var(--muted);font-size:13px;margin-top:24px}
</style>
</head>
<body>
<div class="wrap">
<div class="kicker">ATLAS · Briefing pessoal</div>
<h1>%s</h1>
<div class="bar"><span>%s · toque para abrir</span>%s</div>
%s
<footer>Página privada gerada pelo ATLAS. Não encaminhe este link.</footer>
</div>
</body>
</html>`
