// Package epub builds reflowable EPUB books from a small model, from a JSON
// description, or from the text layer of a PDF. Only the standard library
// writes the EPUB; the generator follows epub.py from the pdf_epub project
// (EPUB 3 with an NCX table so EPUB 2 readers still find the chapters).
package epub

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"io"
	"strings"
	"time"
)

// Block kinds.
const (
	Paragraph = "p"
	Subtitle  = "h2"
	Quote     = "quote"
	Verse     = "verse"
	List      = "list"
	Note      = "note"
)

type Block struct {
	Kind  string
	Text  string
	Items []string // List items
}

type Chapter struct {
	Title  string
	Blocks []Block
}

type Book struct {
	Title    string
	Author   string
	Language string
	Chapters []Chapter
}

// Stats summarizes a book for the reply that accompanies the file.
func (b Book) Stats() (chapters, blocks, words int) {
	for _, c := range b.Chapters {
		blocks += len(c.Blocks)
		for _, block := range c.Blocks {
			words += len(strings.Fields(block.Text))
			for _, item := range block.Items {
				words += len(strings.Fields(item))
			}
		}
	}
	return len(b.Chapters), blocks, words
}

const css = `body { margin: 2%; line-height: 1.35; }
h1, h2 { page-break-after: avoid; }
p { margin: 0.45em 0; text-align: justify; }
blockquote { margin: 0.4em 0 0.4em 1em; font-style: italic; }
.verse { white-space: pre-wrap; text-align: left; }
.note { font-size: 0.9em; }
.plain-list { list-style: none; padding-left: 1em; }
`

// maxBlocksPerFile keeps each XHTML file small for e-ink readers.
const maxBlocksPerFile = 180

// xmlText drops characters XML does not allow.
func xmlText(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			return r
		case r < 0x20, r >= 0xD800 && r < 0xE000, r == 0xFFFE, r == 0xFFFF:
			return -1
		}
		return r
	}, s)
}

func esc(s string) string { return html.EscapeString(xmlText(s)) }

func xhtml(title, body, lang string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>` +
		`<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" xml:lang="` + esc(lang) + `" lang="` + esc(lang) + `">` +
		`<head><title>` + esc(title) + `</title><link rel="stylesheet" type="text/css" href="book.css"/></head><body>` + body + `</body></html>`
}

func renderBlock(b Block, id string) string {
	switch b.Kind {
	case Subtitle:
		return `<h2 id="` + id + `">` + esc(b.Text) + `</h2>`
	case Quote:
		return `<blockquote id="` + id + `"><p>` + esc(b.Text) + `</p></blockquote>`
	case Verse, Note:
		return `<p id="` + id + `" class="` + b.Kind + `">` + esc(b.Text) + `</p>`
	case List:
		var out strings.Builder
		out.WriteString(`<ul id="` + id + `" class="plain-list">`)
		for _, item := range b.Items {
			out.WriteString(`<li>` + esc(item) + `</li>`)
		}
		out.WriteString(`</ul>`)
		return out.String()
	}
	return `<p id="` + id + `">` + esc(b.Text) + `</p>`
}

type navEntry struct {
	label, target string
	children      []navEntry
}

// Write writes the book as an EPUB 3 file with an NCX table of contents.
func Write(w io.Writer, book Book) error {
	if strings.TrimSpace(book.Title) == "" {
		book.Title = "Livro"
	}
	if book.Language == "" {
		book.Language = "pt-BR"
	}
	var chapters []Chapter
	for _, c := range book.Chapters {
		if strings.TrimSpace(c.Title) != "" || len(c.Blocks) > 0 {
			chapters = append(chapters, c)
		}
	}
	if len(chapters) == 0 {
		return fmt.Errorf("livro sem conteúdo")
	}

	hash := sha256.New()
	io.WriteString(hash, book.Title+"\x00"+book.Author)
	type file struct{ name, body string }
	var files []file
	var nav []navEntry
	for i, c := range chapters {
		title := strings.TrimSpace(c.Title)
		if title == "" {
			title = fmt.Sprintf("Parte %d", i+1)
		}
		entry := navEntry{label: title}
		for part, start := 0, 0; start < len(c.Blocks) || part == 0; part, start = part+1, start+maxBlocksPerFile {
			end := min(start+maxBlocksPerFile, len(c.Blocks))
			name := fmt.Sprintf("cap%03d.xhtml", i+1)
			if part > 0 {
				name = fmt.Sprintf("cap%03d_%d.xhtml", i+1, part+1)
			}
			var body strings.Builder
			if part == 0 && strings.TrimSpace(c.Title) != "" {
				body.WriteString(`<h1 id="c` + fmt.Sprint(i+1) + `">` + esc(title) + `</h1>`)
				entry.target = name + "#c" + fmt.Sprint(i+1)
			} else if part == 0 {
				entry.target = name
			}
			for j := start; j < end; j++ {
				id := fmt.Sprintf("b%d-%d", i+1, j+1)
				body.WriteString("\n" + renderBlock(c.Blocks[j], id))
				io.WriteString(hash, c.Blocks[j].Text)
				if c.Blocks[j].Kind == Subtitle {
					entry.children = append(entry.children, navEntry{label: c.Blocks[j].Text, target: name + "#" + id})
				}
			}
			files = append(files, file{name, xhtml(title, body.String(), book.Language)})
			if end >= len(c.Blocks) {
				break
			}
		}
		nav = append(nav, entry)
	}
	uid := "urn:sha256:" + hex.EncodeToString(hash.Sum(nil))

	var navHTML func([]navEntry) string
	navHTML = func(entries []navEntry) string {
		var out strings.Builder
		out.WriteString("<ol>")
		for _, e := range entries {
			out.WriteString(`<li><a href="` + e.target + `">` + esc(e.label) + `</a>`)
			if len(e.children) > 0 {
				out.WriteString(navHTML(e.children))
			}
			out.WriteString("</li>")
		}
		out.WriteString("</ol>")
		return out.String()
	}
	point := 0
	var ncxHTML func([]navEntry) string
	ncxHTML = func(entries []navEntry) string {
		var out strings.Builder
		for _, e := range entries {
			point++
			fmt.Fprintf(&out, `<navPoint id="np%d" playOrder="%d"><navLabel><text>%s</text></navLabel><content src="%s"/>%s</navPoint>`,
				point, point, esc(e.label), e.target, ncxHTML(e.children))
		}
		return out.String()
	}
	depth := 1
	for _, e := range nav {
		if len(e.children) > 0 {
			depth = 2
		}
	}

	z := zip.NewWriter(w)
	// The mimetype entry comes first and uncompressed.
	mime, err := z.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store})
	if err != nil {
		return err
	}
	io.WriteString(mime, "application/epub+zip")
	put := func(name, body string) error {
		f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Now()})
		if err != nil {
			return err
		}
		_, err = io.WriteString(f, body)
		return err
	}
	var manifest, spine strings.Builder
	manifest.WriteString(`<item id="css" href="book.css" media-type="text/css"/><item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/><item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>`)
	for i, f := range files {
		fmt.Fprintf(&manifest, `<item id="x%d" href="%s" media-type="application/xhtml+xml"/>`, i+1, f.name)
		fmt.Fprintf(&spine, `<itemref idref="x%d"/>`, i+1)
	}
	creator := ""
	if strings.TrimSpace(book.Author) != "" {
		creator = `<dc:creator>` + esc(book.Author) + `</dc:creator>`
	}
	entries := []file{
		{"META-INF/container.xml", `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="EPUB/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`},
		{"EPUB/book.css", css},
	}
	for _, f := range files {
		entries = append(entries, file{"EPUB/" + f.name, f.body})
	}
	entries = append(entries,
		file{"EPUB/nav.xhtml", xhtml("Índice", `<nav epub:type="toc" id="toc"><h1>Índice</h1>`+navHTML(nav)+`</nav>`, book.Language)},
		file{"EPUB/toc.ncx", `<?xml version="1.0" encoding="UTF-8"?><ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1"><head><meta name="dtb:uid" content="` + uid + `"/><meta name="dtb:depth" content="` + fmt.Sprint(depth) + `"/><meta name="dtb:totalPageCount" content="0"/><meta name="dtb:maxPageNumber" content="0"/></head><docTitle><text>` + esc(book.Title) + `</text></docTitle><navMap>` + ncxHTML(nav) + `</navMap></ncx>`},
		file{"EPUB/book.opf", `<?xml version="1.0" encoding="UTF-8"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="bookid"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="bookid">` + uid + `</dc:identifier><dc:title>` + esc(book.Title) + `</dc:title><dc:language>` + esc(book.Language) + `</dc:language>` + creator + `<meta property="dcterms:modified">` + time.Now().UTC().Format("2006-01-02T15:04:05Z") + `</meta></metadata><manifest>` + manifest.String() + `</manifest><spine toc="ncx">` + spine.String() + `</spine></package>`},
	)
	for _, f := range entries {
		if err := put(f.name, f.body); err != nil {
			return err
		}
	}
	return z.Close()
}
