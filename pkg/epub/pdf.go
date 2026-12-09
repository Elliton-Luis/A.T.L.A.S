package epub

// Light PDF to EPUB, after the "rápido" mode of pdf_epub (structure.py):
// text and geometry from the PDF text layer, no OCR and no visual model.
// Lines are rebuilt from glyph positions, page numbers and running heads
// are removed, paragraphs come from spacing and indentation, headings from
// font size and the outline, line-break hyphens are joined when the book
// itself shows the solid word, and paragraphs continue across pages.
import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/ledongthuc/pdf"
)

// ErrNoText means the PDF has no usable text layer (a scan).
var ErrNoText = errors.New("o PDF não tem camada de texto (parece digitalizado); a conversão leve não faz OCR")

var (
	headingPattern = regexp.MustCompile(`(?i)^(cap[íi]tulo|chapter|liber|livro|parte|part)\s+([IVXLCDM]+\b|\d+\b)`)
	sectionNames   = map[string]bool{"prefácio": true, "introdução": true, "prólogo": true, "conclusão": true, "bibliografia": true, "apêndice": true, "anexos": true,
		"sumário": true, "índice": true, "contents": true, "preface": true, "introduction": true, "bibliography": true, "appendix": true, "epílogo": true, "posfácio": true, "apresentação": true}
	listLine        = regexp.MustCompile(`^\s*(?:[•▪◦–\-]|\d{1,3}[.)])\s`)
	wordPattern     = regexp.MustCompile(`[\p{L}]+`)
	hyphenWords     = regexp.MustCompile(`[\p{L}]+-[\p{L}]+`)
	leftWord        = regexp.MustCompile(`([\p{L}]+)-$`)
	rightWord       = regexp.MustCompile(`^([\p{L}]+)`)
	notePattern     = regexp.MustCompile(`^\[?(\d{1,3})\]?[.)]?\s+\S`)
	pageNumber      = regexp.MustCompile(`^(?:\d{1,4}|[ivxlcdm]{1,7}|[IVXLCDM]{1,7})$`)
	numberedHeading = regexp.MustCompile(`^(\d{1,2}(?:\.\d{1,2}){0,3})\.?\s+\p{Lu}\p{L}`)
	twoLetters      = regexp.MustCompile(`\p{L}{2}`)
	tocEntry        = regexp.MustCompile(`\D\s+\d{1,4}$`)
	boldFont        = regexp.MustCompile(`(?i)bold|black|heavy|demi|semibold|,b$`)
	junkTitle       = regexp.MustCompile(`(?i)^(untitled|sem t[íi]tulo|microsoft word|document\d*|\d+)$|\.(docx?|pdf|odt|indd|tex)$`)
)

type textLine struct {
	text         string
	x0, x1, y    float64 // y is the baseline, growing upwards
	size         float64
	bold         float64 // share of the line's letters in a bold font
	page         int
	pageW, pageH float64
}

type textBlock struct {
	lines []textLine
	top   bool // first block of its page
}

// buildLines turns positioned glyphs into lines sorted top to bottom.
func buildLines(glyphs []pdf.Text, page int, width, height float64) []textLine {
	sort.SliceStable(glyphs, func(i, j int) bool {
		if math.Abs(glyphs[i].Y-glyphs[j].Y) > 1.5 {
			return glyphs[i].Y > glyphs[j].Y
		}
		return glyphs[i].X < glyphs[j].X
	})
	// When the page draws its own spaces, a small gap is only kerning.
	spaces, runeCount := 0, 0
	for _, g := range glyphs {
		spaces += strings.Count(g.S, " ")
		runeCount += len([]rune(g.S))
	}
	wordGap := 0.2
	if spaces*14 >= runeCount {
		wordGap = 0.45
	}
	var lines []textLine
	var group []pdf.Text
	flush := func() {
		if len(group) == 0 {
			return
		}
		sort.SliceStable(group, func(i, j int) bool { return group[i].X < group[j].X })
		var b strings.Builder
		sizes := map[float64]int{}
		boldRunes, runes := 0, 0
		prevEnd, prevX, prevS := math.Inf(-1), math.Inf(-1), ""
		x0, x1 := group[0].X, group[0].X
		for _, g := range group {
			// Unmapped glyphs (U+FFFD) and line breaks inside text runs carry no
			// text; spacing comes from geometry alone.
			g.S = strings.NewReplacer("\uFFFD", "", "\n", "", "\r", "").Replace(g.S)
			if g.S == "" {
				continue
			}
			if g.W > 0 && g.S == prevS && math.Abs(g.X-prevX) < g.W*0.3 {
				continue // glyph drawn twice for fake bold
			}
			// Without widths (fonts lacking /Widths, CID fonts) the width is
			// estimated; glyphs all reported at the run origin follow each other.
			x, width := g.X, g.W
			if width <= 0 {
				width = estimateWidth(g.S, g.FontSize)
				if b.Len() > 0 && math.Abs(g.X-prevX) < 0.01 {
					x = prevEnd
				}
			}
			gap := x - prevEnd
			current := b.String()
			if b.Len() > 0 && gap > g.FontSize*wordGap && !strings.HasSuffix(current, " ") && !strings.HasPrefix(g.S, " ") {
				b.WriteByte(' ')
			}
			b.WriteString(g.S)
			sizes[math.Round(g.FontSize*2)/2] += len([]rune(g.S))
			runes += len([]rune(g.S))
			if boldFont.MatchString(g.Font) {
				boldRunes += len([]rune(g.S))
			}
			prevEnd, prevX, prevS = x+width, g.X, g.S
			x1 = math.Max(x1, x+width)
		}
		text := strings.Join(strings.Fields(b.String()), " ")
		if text != "" {
			size, best := 0.0, -1
			for s, n := range sizes {
				if n > best || n == best && s > size {
					size, best = s, n
				}
			}
			lines = append(lines, textLine{text: text, x0: x0, x1: x1, y: group[0].Y, size: size, bold: float64(boldRunes) / float64(runes), page: page, pageW: width, pageH: height})
		}
		group = group[:0]
	}
	for _, g := range glyphs {
		if g.S == "" {
			continue
		}
		if len(group) > 0 {
			tolerance := math.Max(1.5, math.Max(group[0].FontSize, g.FontSize)*0.4)
			if math.Abs(g.Y-group[0].Y) > tolerance {
				flush()
			}
		}
		group = append(group, g)
	}
	flush()
	return lines
}

// estimateWidth guesses a run's advance from typical letter widths.
func estimateWidth(s string, size float64) float64 {
	em := 0.0
	for _, r := range s {
		switch {
		case strings.ContainsRune("ijlI.,;:'!|ftr()[]´`", r):
			em += 0.3
		case strings.ContainsRune("mwMW", r):
			em += 0.85
		case r == ' ':
			em += 0.28
		case unicode.IsUpper(r):
			em += 0.68
		default:
			em += 0.52
		}
	}
	return em * size
}

// marginKey identifies a running head or footer independent of page numbers.
func marginKey(l textLine) (string, bool) {
	rel := l.y / l.pageH
	if l.pageH <= 0 || rel > 0.06 && rel < 0.925 || len([]rune(l.text)) > 90 {
		return "", false
	}
	key := strings.ToLower(strings.TrimFunc(l.text, func(r rune) bool {
		return unicode.IsDigit(r) || unicode.IsSpace(r) || r == '|' || r == '-' || r == '—'
	}))
	side := "b"
	if rel > 0.5 {
		side = "t"
	}
	return side + "|" + key, true
}

func removeMargins(pages [][]textLine) {
	counts := map[string]map[int]bool{}
	for _, lines := range pages {
		for _, l := range lines {
			if key, ok := marginKey(l); ok {
				if counts[key] == nil {
					counts[key] = map[int]bool{}
				}
				counts[key][l.page] = true
			}
		}
	}
	for i, lines := range pages {
		kept := lines[:0]
		for _, l := range lines {
			key, margin := marginKey(l)
			bare := strings.TrimSpace(strings.Trim(l.text, "-—|"))
			if margin && (pageNumber.MatchString(bare) || len(key) > 2 && len(counts[key]) >= 4 && !sectionNames[strings.ToLower(bare)] && !headingPattern.MatchString(bare)) {
				continue
			}
			kept = append(kept, l)
		}
		pages[i] = kept
	}
}

func median(values []float64, fallback float64) float64 {
	if len(values) == 0 {
		return fallback
	}
	sort.Float64s(values)
	return values[len(values)/2]
}

func terminal(text string) bool {
	return strings.HasSuffix(text, ".") || strings.HasSuffix(text, "?") || strings.HasSuffix(text, "!") ||
		strings.HasSuffix(text, ":") || strings.HasSuffix(text, "…") || strings.HasSuffix(text, "\"") ||
		strings.HasSuffix(text, "”") || strings.HasSuffix(text, "»")
}

func startsLower(text string) bool {
	for _, r := range text {
		return unicode.IsLower(r)
	}
	return false
}

// joiner decides how two lines connect, after connection() in structure.py.
type joiner struct{ solid, hyphenated map[string]bool }

func (j joiner) join(left, right string) string {
	if strings.HasSuffix(left, "­") {
		return strings.TrimSuffix(left, "­") + right
	}
	a, b := leftWord.FindStringSubmatch(left), rightWord.FindStringSubmatch(right)
	if a != nil && b != nil && startsLower(b[1]) {
		joined, hyphen := strings.ToLower(a[1]+b[1]), strings.ToLower(a[1]+"-"+b[1])
		// The book itself decides: a hyphenated form seen elsewhere keeps its
		// hyphen; otherwise a line-end hyphen before a lowercase word is a
		// typesetting break (structure.py keeps that case; here it is joined,
		// since a light conversion has no preview to review it).
		if j.hyphenated[hyphen] && !j.solid[joined] {
			return left + right
		}
		return strings.TrimSuffix(left, "-") + right
	}
	return left + " " + right
}

// mediaBox returns the page size, inherited from parent page nodes.
func mediaBox(page pdf.Value) pdf.Value {
	for v := page; !v.IsNull(); v = v.Key("Parent") {
		if box := v.Key("MediaBox"); box.Len() == 4 {
			return box
		}
	}
	return pdf.Value{}
}

// FromPDF reads a PDF and rebuilds it as a book. ctx bounds the work.
func FromPDF(ctx context.Context, path, fallbackTitle string) (book Book, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("PDF ilegível: %v", r)
		}
	}()
	file, reader, err := pdf.Open(path)
	if err != nil {
		return book, fmt.Errorf("não foi possível abrir o PDF: %w", err)
	}
	defer file.Close()

	book.Title, book.Author = fallbackTitle, ""
	info := reader.Trailer().Key("Info")
	if title := strings.TrimSpace(info.Key("Title").Text()); title != "" && !junkTitle.MatchString(title) {
		book.Title = title
	}
	book.Author = strings.TrimSpace(info.Key("Author").Text())

	outline := map[string]bool{}
	var walk func(pdf.Outline)
	walk = func(o pdf.Outline) {
		if t := strings.ToLower(strings.Join(strings.Fields(o.Title), " ")); t != "" {
			outline[t] = true
		}
		for _, c := range o.Child {
			walk(c)
		}
	}
	walk(reader.Outline())

	total := reader.NumPage()
	pages := make([][]textLine, 0, total)
	chars := 0
	for n := 1; n <= total; n++ {
		if err := ctx.Err(); err != nil {
			return book, fmt.Errorf("o PDF é grande demais para converter a tempo (parei na página %d de %d)", n, total)
		}
		page := reader.Page(n)
		if page.V.IsNull() {
			continue
		}
		box := mediaBox(page.V)
		width, height := box.Index(2).Float64()-box.Index(0).Float64(), box.Index(3).Float64()-box.Index(1).Float64()
		if width <= 0 || height <= 0 {
			width, height = 595, 842 // A4
		}
		var lines []textLine
		func() {
			defer func() { _ = recover() }() // one broken page must not lose the book
			glyphs := page.Content().Text
			repairs, unreadable := fontRepairs(page)
			repairText(glyphs, repairs, unreadable)
			lines = buildLines(glyphs, n, width, height)
		}()
		for i := range lines {
			lines[i].y -= box.Index(1).Float64()
			chars += len(lines[i].text)
		}
		pages = append(pages, lines)
	}
	if total == 0 || chars < 80*len(pages) && chars < 2000 {
		return book, ErrNoText
	}
	removeMargins(pages)

	// Statistics over the whole book: body size, line spacing, words.
	j := joiner{solid: map[string]bool{}, hyphenated: map[string]bool{}}
	sizeChars := map[float64]int{}
	for _, lines := range pages {
		for _, l := range lines {
			sizeChars[l.size] += len(l.text)
			for _, w := range wordPattern.FindAllString(l.text, -1) {
				j.solid[strings.ToLower(w)] = true
			}
			for _, w := range hyphenWords.FindAllString(l.text, -1) {
				j.hyphenated[strings.ToLower(w)] = true
			}
		}
	}
	body, best := 11.0, -1
	for s, n := range sizeChars {
		if n > best {
			body, best = s, n
		}
	}
	var gaps []float64
	for _, lines := range pages {
		for i := 1; i < len(lines); i++ {
			if gap := lines[i-1].y - lines[i].y; gap > 0 && math.Abs(lines[i].size-body) < 0.6 && math.Abs(lines[i-1].size-body) < 0.6 {
				gaps = append(gaps, gap)
			}
		}
	}
	spacing := median(gaps, body*1.3)

	// Blocks per page from spacing, size changes and indentation.
	var blocks []textBlock
	for _, lines := range pages {
		var lefts, rights []float64
		for _, l := range lines {
			if math.Abs(l.size-body) < 0.6 && len(l.text) > 40 {
				lefts = append(lefts, l.x0)
				rights = append(rights, l.x1)
			}
		}
		left, right := median(lefts, 0), median(rights, 0)
		for i, l := range lines {
			start := i == 0
			if !start {
				prev := lines[i-1]
				gap := prev.y - l.y
				indented := left > 0 && l.x0 > left+body*0.8 && l.x0 < left+body*6
				shortPrev := right > 0 && prev.x1 < right-body*3 && terminal(prev.text)
				sizeChange := math.Abs(l.size-prev.size) > math.Max(prev.size, l.size)*0.12
				boldChange := math.Abs(l.bold-prev.bold) > 0.6
				start = gap > spacing*1.45 || gap < 0 || sizeChange || boldChange || indented && math.Abs(l.size-body) < 0.6 || shortPrev
			}
			if start {
				blocks = append(blocks, textBlock{top: i == 0})
			}
			blocks[len(blocks)-1].lines = append(blocks[len(blocks)-1].lines, l)
		}
	}

	// Classify blocks and assemble chapters.
	current := Chapter{}
	// A title with no text under it (cover, title page) is not a chapter:
	// it opens the next chapter that has content.
	var carried []Block
	flushChapter := func() {
		switch {
		case len(current.Blocks) > 0:
			current.Blocks = append(carried, current.Blocks...)
			carried = nil
			book.Chapters = append(book.Chapters, current)
		case current.Title != "":
			carried = append(carried, Block{Kind: Subtitle, Text: current.Title})
		}
		current = Chapter{}
	}
	var lastPage, lastNumber int
	for _, b := range blocks {
		var sizes []float64
		texts := make([]string, len(b.lines))
		boldRunes, runes := 0.0, 0.0
		for i, l := range b.lines {
			sizes = append(sizes, l.size)
			texts[i] = l.text
			n := float64(len([]rune(l.text)))
			boldRunes, runes = boldRunes+l.bold*n, runes+n
		}
		size := median(sizes, body)
		joined := strings.Join(texts, " ")
		short := len([]rune(joined)) <= 140 && len(b.lines) <= 3
		lowered := strings.ToLower(strings.TrimRight(joined, ":. "))
		hasLetter := twoLetters.MatchString(joined) // a word, not a lone symbol
		first := b.lines[0]
		listItems := 0
		for _, t := range texts {
			if listLine.MatchString(t) {
				listItems++
			}
		}
		kind := Paragraph
		switch {
		case short && hasLetter && (outline[strings.ToLower(strings.Join(strings.Fields(joined), " "))] || headingPattern.MatchString(joined) || sectionNames[lowered] || size >= body*1.38):
			kind = "h1"
		case short && hasLetter && size >= body*1.16 && len(b.lines) <= 2 && !terminal(joined):
			kind = Subtitle
		case short && hasLetter && len(b.lines) <= 2 && boldRunes >= runes*0.8 && size >= body*0.95 && !terminal(joined) && !tocEntry.MatchString(joined):
			// Bold at body size (ABNT theses, reports): "1 INTRODUÇÃO" opens a
			// chapter and "2.1 Objetivos" a section; an unnumbered all-caps
			// title counts only at the top of a page ("RESUMO"), since bold
			// labels inside figures and tables look the same.
			// Chapter numbers only grow: a bold "2 Agregado" inside a table
			// after chapter 4 is not a chapter.
			if m := numberedHeading.FindStringSubmatch(joined); m != nil {
				number, _ := strconv.Atoi(strings.SplitN(m[1], ".", 2)[0])
				switch {
				case number < lastNumber || number > lastNumber+2:
				case strings.Contains(m[1], "."):
					kind = Subtitle
				case number > lastNumber:
					kind, lastNumber = "h1", number
				}
			} else if b.top && strings.ToUpper(joined) == joined && len(wordPattern.FindString(joined)) > 3 {
				kind = "h1"
			}
		case notePattern.MatchString(joined) && first.pageH > 0 && first.y < first.pageH*0.33 && size < body*0.89:
			kind = Note
		case len(b.lines) > 1 && listItems >= len(b.lines)-1:
			kind = List
		}

		switch kind {
		case "h1":
			// "Capítulo 3" followed by its name on the next block stays one title.
			if len(current.Blocks) == 0 && current.Title != "" && headingPattern.MatchString(current.Title) && len([]rune(current.Title)) < 20 {
				current.Title += " — " + joined
			} else {
				flushChapter()
				current.Title = joined
			}
		case List:
			current.Blocks = append(current.Blocks, Block{Kind: List, Items: texts})
		default:
			text := texts[0]
			for _, t := range texts[1:] {
				text = j.join(text, t)
			}
			n := len(current.Blocks)
			// A paragraph cut by the page break continues on the next page.
			if kind == Paragraph && n > 0 && current.Blocks[n-1].Kind == Paragraph && first.page == lastPage+1 &&
				(startsLower(text) || strings.HasSuffix(current.Blocks[n-1].Text, "-")) && !terminal(current.Blocks[n-1].Text) {
				current.Blocks[n-1].Text = j.join(current.Blocks[n-1].Text, text)
			} else {
				current.Blocks = append(current.Blocks, Block{Kind: kind, Text: text})
			}
		}
		lastPage = b.lines[len(b.lines)-1].page
	}
	flushChapter()
	if len(carried) > 0 {
		book.Chapters = append(book.Chapters, Chapter{Blocks: carried})
	}
	if len(book.Chapters) == 0 {
		return book, ErrNoText
	}
	return book, nil
}

// TitleFromFileName turns "meu_livro-v2.pdf" into "meu livro v2".
func TitleFromFileName(name string) string {
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	base = strings.NewReplacer("_", " ", "-", " ").Replace(base)
	return strings.Join(strings.Fields(base), " ")
}
