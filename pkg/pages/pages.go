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
	boldPattern   = regexp.MustCompile(`\*([^*\n]+)\*`)
	italicPattern = regexp.MustCompile(`(^|[\s(])_([^_\n]+)_`)
	bulletPattern = regexp.MustCompile(`^(?:[•\-–]|\d+\.)\s+`)
)

// inline converts Telegram Markdown (*bold*, _italic_) and bare URLs.
func inline(line string) string {
	var out strings.Builder
	last := 0
	for _, m := range urlPattern.FindAllStringIndex(line, -1) {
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
	text = html.EscapeString(text)
	text = boldPattern.ReplaceAllString(text, "<strong>$1</strong>")
	return italicPattern.ReplaceAllString(text, "$1<em>$2</em>")
}

// bodyHTML turns a section's chat text into paragraphs and lists.
func bodyHTML(body string) string {
	var out strings.Builder
	inList, inPara := false, false
	closeAll := func() {
		if inList {
			out.WriteString("</ul>")
			inList = false
		}
		if inPara {
			out.WriteString("</p>")
			inPara = false
		}
	}
	for _, raw := range strings.Split(strings.ReplaceAll(body, "\r", ""), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			closeAll()
			continue
		}
		if bulletPattern.MatchString(line) {
			if inPara {
				out.WriteString("</p>")
				inPara = false
			}
			if !inList {
				out.WriteString("<ul>")
				inList = true
			}
			out.WriteString("<li>" + inline(bulletPattern.ReplaceAllString(line, "")) + "</li>")
			continue
		}
		if inList {
			// Continuation lines (date, link) belong to the previous item.
			s := out.String()
			if strings.HasSuffix(s, "</li>") {
				out.Reset()
				out.WriteString(strings.TrimSuffix(s, "</li>") + "<br>" + inline(line) + "</li>")
				continue
			}
		}
		if inPara {
			out.WriteString("<br>")
		} else {
			out.WriteString("<p>")
			inPara = true
		}
		out.WriteString(inline(line))
	}
	closeAll()
	return out.String()
}

var weekdays = []string{"domingo", "segunda-feira", "terça-feira", "quarta-feira", "quinta-feira", "sexta-feira", "sábado"}
var months = []string{"janeiro", "fevereiro", "março", "abril", "maio", "junho", "julho", "agosto", "setembro", "outubro", "novembro", "dezembro"}

// RenderBriefing builds a self-contained page with one card per section.
func RenderBriefing(day time.Time, sections []Section) []byte {
	var nav, cards strings.Builder
	for i, section := range sections {
		id := fmt.Sprintf("s%d", i+1)
		title := html.EscapeString(strings.Trim(section.Title, "* "))
		fmt.Fprintf(&nav, `<a href="#%s">%s</a>`, id, title)
		fmt.Fprintf(&cards, `<section id="%s"><h2>%s</h2>%s</section>`, id, title, bodyHTML(section.Body))
	}
	when := fmt.Sprintf("%s, %d de %s de %d", weekdays[day.Weekday()], day.Day(), months[day.Month()-1], day.Year())
	return []byte(fmt.Sprintf(pageTemplate, html.EscapeString(day.Format("02/01/2006")), html.EscapeString(when), nav.String(), cards.String()))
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
:root{--bg:#f6f5f1;--card:#fff;--ink:#1d1d1b;--muted:#6b6a65;--line:#e4e2db;--accent:#2f5d50}
@media (prefers-color-scheme:dark){:root{--bg:#141413;--card:#1e1e1c;--ink:#ecebe6;--muted:#a3a19a;--line:#2e2e2b;--accent:#8fc1ae}}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--ink);font:17px/1.6 Georgia,"Iowan Old Style","Times New Roman",serif}
header,main{max-width:720px;margin:0 auto;padding:0 20px}
header{padding-top:40px;padding-bottom:8px}
.kicker{font:600 12px/1 system-ui,sans-serif;letter-spacing:.12em;text-transform:uppercase;color:var(--accent)}
h1{font-size:32px;line-height:1.2;margin:10px 0 4px;font-weight:600}
nav{display:flex;flex-wrap:wrap;gap:8px;margin:20px 0 8px}
nav a{font:500 13px/1 system-ui,sans-serif;color:var(--ink);text-decoration:none;border:1px solid var(--line);background:var(--card);border-radius:999px;padding:8px 12px}
nav a:hover{border-color:var(--accent)}
section{background:var(--card);border:1px solid var(--line);border-radius:14px;padding:22px 24px;margin:16px 0;scroll-margin-top:16px}
h2{font:600 13px/1.3 system-ui,sans-serif;letter-spacing:.08em;text-transform:uppercase;color:var(--accent);margin:0 0 12px}
p{margin:0 0 12px}ul{margin:0 0 12px;padding-left:20px}li{margin:0 0 10px}
a{color:var(--accent);overflow-wrap:anywhere}
strong{font-weight:600}
footer{max-width:720px;margin:0 auto;padding:12px 20px 48px;color:var(--muted);font:13px/1.5 system-ui,sans-serif}
</style>
</head>
<body>
<header><div class="kicker">ATLAS · Briefing pessoal</div><h1>%s</h1></header>
<main><nav aria-label="Seções">%s</nav>%s</main>
<footer>Página privada gerada pelo ATLAS. Não encaminhe este link.</footer>
</body>
</html>`
