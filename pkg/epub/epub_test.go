package epub

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ledongthuc/pdf"
)

// line is one text line placed on a test page.
type line struct {
	x, y, size float64
	text       string
	font       string // "" Helvetica, "B" Helvetica-Bold, "L" ligatures in /Differences
}

// writeTestPDF writes a minimal PDF with Helvetica (WinAnsi) text lines.
// The "L" font encodes "fi" as 0x1E through /Differences, like the PDFs
// of typesetting tools, and keeps WinAnsi as its base encoding.
func writeTestPDF(t *testing.T, pages [][]line) string {
	t.Helper()
	var objects []string
	add := func(body string) int {
		objects = append(objects, body)
		return len(objects)
	}
	add("<< /Type /Catalog /Pages 2 0 R >>")
	add("") // pages, filled below
	fonts := fmt.Sprintf("/F1 %d 0 R /FB %d 0 R /FL %d 0 R",
		add("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>"),
		add("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>"),
		add("<< /Type /Font /Subtype /Type1 /BaseFont /ABCDEF+Garamond /Encoding << /BaseEncoding /WinAnsiEncoding /Differences [30 /f_i /T_h] >> >>"))
	var kids []string
	for _, page := range pages {
		var content strings.Builder
		for _, l := range page {
			// WinAnsi matches Latin-1 for Portuguese letters.
			var latin1 []byte
			for _, r := range l.text {
				if r > 0xFF {
					t.Fatalf("caractere fora do WinAnsi: %q", r)
				}
				latin1 = append(latin1, byte(r))
			}
			encoded := string(latin1)
			escaped := strings.NewReplacer(`\`, `\\`, "(", `\(`, ")", `\)`).Replace(encoded)
			font := map[string]string{"": "F1", "B": "FB", "L": "FL"}[l.font]
			fmt.Fprintf(&content, "BT /%s %.1f Tf %.1f %.1f Td (%s) Tj ET\n", font, l.size, l.x, l.y, escaped)
		}
		stream := add(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", content.Len(), content.String()))
		kids = append(kids, fmt.Sprintf("%d 0 R", add(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << %s >> >> /Contents %d 0 R >>", fonts, stream))))
	}
	objects[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(kids))
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, body := range objects {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	path := filepath.Join(t.TempDir(), "livro_de_teste.pdf")
	if err := os.WriteFile(path, out.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// bookPage lays out a page like a printed book: running head, body lines
// 14pt apart starting at top, page number at the bottom.
func bookPage(number int, top float64, body []line) []line {
	page := []line{{250, 810, 9, "O Livro de Teste", ""}}
	y := top
	for _, l := range body {
		if l.y != 0 {
			y = l.y
		}
		page = append(page, line{l.x, y, l.size, l.text, l.font})
		y -= 14
	}
	return append(page, line{290, 30, 9, fmt.Sprint(number), ""})
}

func p(x float64, text string) line        { return line{x: x, size: 11, text: text} }
func at(y, size float64, text string) line { return line{x: 72, y: y, size: size, text: text} }

func TestFromPDFRebuildsChaptersParagraphsAndHyphens(t *testing.T) {
	path := writeTestPDF(t, [][]line{
		bookPage(1, 700, []line{
			at(740, 20, "Capítulo 1"),
			{x: 90, y: 700, size: 11, text: "Este é o primeiro parágrafo do livro, com um compro-"},
			p(72, "misso firme de manter o texto inteiro e corrido para o"),
			p(72, "leitor, mesmo quando a linha termina."),
			p(90, "O segundo parágrafo começa recuado e segue até o fim da"),
			p(72, "página com uma frase que continua na"),
		}),
		bookPage(2, 780, []line{
			p(72, "página seguinte sem perder nada do sentido e termina aqui."),
			p(90, "Um compromisso é mencionado de novo, sem hífen, nesta linha"),
			p(72, "de texto comum que encerra o capítulo com um ponto final."),
		}),
		bookPage(3, 700, []line{
			at(740, 20, "Capítulo 2"),
			at(712, 20, "O Retorno"),
			{x: 90, y: 680, size: 11, text: "O segundo capítulo começa com um parágrafo de abertura que"},
			p(72, "ocupa duas linhas e termina normalmente aqui."),
			at(620, 13.5, "Uma seção"),
			{x: 90, y: 595, size: 11, text: "Texto da seção, que também ocupa a largura toda da linha"},
			p(72, "e termina com ponto."),
		}),
		bookPage(4, 780, []line{
			p(90, "Último parágrafo do livro, que fecha a história com calma e"),
			p(72, "sem pressa alguma, como deve ser."),
		}),
	})
	book, err := FromPDF(context.Background(), path, "Livro de teste")
	if err != nil {
		t.Fatal(err)
	}
	if len(book.Chapters) != 2 || book.Chapters[0].Title != "Capítulo 1" || book.Chapters[1].Title != "Capítulo 2 — O Retorno" {
		for _, c := range book.Chapters {
			t.Logf("%q %d", c.Title, len(c.Blocks))
		}
		t.Fatalf("capítulos errados")
	}
	first := book.Chapters[0].Blocks
	all := ""
	for _, c := range book.Chapters {
		for _, b := range c.Blocks {
			all += "\n[" + b.Kind + "] " + b.Text
		}
	}
	checks := []struct {
		ok   bool
		what string
	}{
		{len(first) == 3, "três parágrafos no capítulo 1 (o da quebra de página unido)"},
		{strings.Contains(first[0].Text, "um compromisso firme"), "hífen de fim de linha unido"},
		{strings.Contains(first[1].Text, "continua na página seguinte sem perder"), "parágrafo unido entre páginas"},
		{!strings.Contains(all, "O Livro de Teste"), "cabeçalho repetido removido"},
		{!strings.Contains(all, "] 2\n") && !strings.HasSuffix(all, "] 4"), "números de página removidos"},
		{strings.Contains(all, "[h2] Uma seção"), "subtítulo pelo tamanho da fonte"},
	}
	for _, c := range checks {
		if !c.ok {
			t.Errorf("%s:%s", c.what, all)
		}
	}
}

// Theses and reports (ABNT) mark headings with bold at the body size.
func TestFromPDFBoldNumberedHeadingsAndLigatures(t *testing.T) {
	bold := func(text string) line { return line{x: 72, size: 11, text: text, font: "B"} }
	path := writeTestPDF(t, [][]line{
		bookPage(1, 760, []line{
			bold("RESUMO"),
			p(72, "Este trabalho avalia pisos de concreto com resíduos e mostra"),
			p(72, "os resultados obtidos em laboratório com cuidado e método."),
		}),
		bookPage(2, 760, []line{
			bold("1 INTRODUÇÃO"),
			p(90, "O emprego de pisos intertravados cresce no país inteiro há"),
			p(72, "anos, segundo os fabricantes e as normas técnicas vigentes."),
			bold("1.1 Objetivos"),
			{x: 90, size: 11, text: "A identi\u001ecação dos materiais é o \u0093primeiro passo\u0094 do", font: "L"},
			p(72, "trabalho, feita com ensaios simples e repetidos em série."),
		}),
		bookPage(3, 760, []line{
			bold("2 MÉTODO"),
			p(90, "Os corpos de prova foram moldados e curados por vinte e oito"),
			p(72, "dias antes dos ensaios de compressão e de absorção de água."),
			bold("1 Cimento"),
			p(72, "Tabela com materiais usados na mistura de referência adotada."),
		}),
		bookPage(4, 760, []line{
			p(90, "Os resultados confirmam o que a revisão da literatura previa."),
		}),
	})
	book, err := FromPDF(context.Background(), path, "Tese")
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	all := ""
	for _, c := range book.Chapters {
		titles = append(titles, c.Title)
		for _, b := range c.Blocks {
			all += "\n[" + b.Kind + "] " + b.Text
		}
	}
	if strings.Join(titles, "|") != "RESUMO|1 INTRODUÇÃO|2 MÉTODO" {
		t.Fatalf("capítulos: %q%s", titles, all)
	}
	for _, want := range []string{"[h2] 1.1 Objetivos", "A identificação dos materiais é o “primeiro passo” do", "[p] 1 Cimento"} {
		if !strings.Contains(all, want) {
			t.Errorf("falta %q:%s", want, all)
		}
	}
}

func TestGlyphTextAndWidthEstimate(t *testing.T) {
	for name, want := range map[string]string{"f_i": "fi", "T_h": "Th", "f_f_l": "ffl", "uni2010": "‐", "a": "a", "germandbls": ""} {
		if got := glyphText(name); got != want {
			t.Errorf("glyphText(%q) = %q, want %q", name, got, want)
		}
	}
	// CID fonts report no widths: "Parâmetro" drawn glyph by glyph must not
	// gain a space after the wide "m".
	var glyphs []pdf.Text
	x := 100.0
	for _, r := range "Parâmetro" {
		glyphs = append(glyphs, pdf.Text{Font: "SegoeUI", FontSize: 10, X: x, Y: 500, S: string(r)})
		x += map[rune]float64{'m': 8.6, 'r': 3.5, 't': 3.4}[r] + 5.5*map[bool]float64{true: 1}[!strings.ContainsRune("mrt", r)]
	}
	if lines := buildLines(glyphs, 1, 595, 842); len(lines) != 1 || lines[0].text != "Parâmetro" {
		t.Fatalf("%+v", lines)
	}
}

func TestFromPDFWithoutTextAsksForOCR(t *testing.T) {
	path := writeTestPDF(t, [][]line{{}, {}})
	if _, err := FromPDF(context.Background(), path, "x"); !errors.Is(err, ErrNoText) {
		t.Fatal(err)
	}
}

func TestFromJSONAndWriteProduceAValidEPUB(t *testing.T) {
	book, err := FromJSON([]byte(JSONExample), "reserva")
	if err != nil {
		t.Fatal(err)
	}
	if book.Title != "Meu livro" || book.Author != "Nome" || len(book.Chapters) != 3 {
		t.Fatalf("%+v", book)
	}
	if b := book.Chapters[0].Blocks; len(b) != 3 || b[2].Kind != Subtitle {
		t.Fatalf("%+v", b)
	}
	if b := book.Chapters[2].Blocks; b[0].Kind != Quote || b[1].Kind != List || len(b[1].Items) != 2 {
		t.Fatalf("%+v", b)
	}
	// English keys and a bare list of chapters also work.
	if b, err := FromJSON([]byte(`[{"title":"One","paragraphs":["A & B < C"]}]`), "Fallback"); err != nil || b.Title != "Fallback" || b.Chapters[0].Title != "One" {
		t.Fatal(b, err)
	}
	if _, err := FromJSON([]byte(`{"titulo":"vazio"}`), ""); err == nil {
		t.Fatal("JSON sem conteúdo aceito")
	}

	book.Chapters[1].Blocks = append(book.Chapters[1].Blocks, Block{Kind: Paragraph, Text: "A & B < C \x01"})
	var out bytes.Buffer
	if err := Write(&out, book); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if z.File[0].Name != "mimetype" || z.File[0].Method != zip.Store {
		t.Fatal("mimetype deve ser a primeira entrada, sem compressão")
	}
	files := map[string]string{}
	for _, f := range z.File {
		r, _ := f.Open()
		data, _ := io.ReadAll(r)
		files[f.Name] = string(data)
	}
	for name, body := range files {
		if name == "mimetype" || strings.HasSuffix(name, ".css") {
			continue
		}
		decoder := xml.NewDecoder(strings.NewReader(body))
		for {
			if _, err := decoder.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("%s não é XML bem formado: %v", name, err)
			}
		}
	}
	for _, name := range []string{"META-INF/container.xml", "EPUB/book.opf", "EPUB/nav.xhtml", "EPUB/toc.ncx", "EPUB/cap001.xhtml", "EPUB/cap003.xhtml"} {
		if files[name] == "" {
			t.Errorf("faltou %s", name)
		}
	}
	if !strings.Contains(files["EPUB/cap002.xhtml"], "A &amp; B &lt; C ") || strings.Contains(files["EPUB/cap002.xhtml"], "\x01") {
		t.Error("texto não escapado")
	}
	if !strings.Contains(files["EPUB/nav.xhtml"], "Um subtítulo") || !strings.Contains(files["EPUB/book.opf"], "<dc:creator>Nome</dc:creator>") {
		t.Error("índice ou metadados incompletos")
	}
}

func TestWriteSplitsLongChapters(t *testing.T) {
	var blocks []Block
	for i := 0; i < maxBlocksPerFile*2+5; i++ {
		blocks = append(blocks, Block{Kind: Paragraph, Text: fmt.Sprint("parágrafo ", i)})
	}
	var out bytes.Buffer
	if err := Write(&out, Book{Title: "Longo", Chapters: []Chapter{{Title: "Único", Blocks: blocks}}}); err != nil {
		t.Fatal(err)
	}
	z, _ := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	parts := 0
	for _, f := range z.File {
		if strings.HasPrefix(f.Name, "EPUB/cap001") {
			parts++
		}
	}
	if parts != 3 {
		t.Fatalf("%d arquivos para o capítulo longo", parts)
	}
}
