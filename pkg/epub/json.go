package epub

import (
	"encoding/json"
	"errors"
	"strings"
)

// JSONExample documents the accepted format. Keys may be in Portuguese or
// English; a chapter takes "texto" (paragraphs separated by blank lines,
// "## " for a subtitle, "> " for a quote), "paragrafos" or typed "blocos".
// A top-level array is read as the list of chapters.
const JSONExample = `{
  "titulo": "Meu livro",
  "autor": "Nome",
  "idioma": "pt-BR",
  "capitulos": [
    {"titulo": "Capítulo 1", "texto": "Primeiro parágrafo.\n\nSegundo parágrafo.\n\n## Um subtítulo"},
    {"titulo": "Capítulo 2", "paragrafos": ["Um parágrafo.", "Outro."]},
    {"titulo": "Capítulo 3", "blocos": [
      {"tipo": "citacao", "texto": "Uma citação."},
      {"tipo": "lista", "itens": ["um", "dois"]}
    ]}
  ]
}`

type object map[string]json.RawMessage

// pick returns the first key present, decoded into into.
func (o object) pick(into any, keys ...string) bool {
	for _, key := range keys {
		if raw, ok := o[key]; ok && json.Unmarshal(raw, into) == nil {
			return true
		}
	}
	return false
}

func (o object) text(keys ...string) string {
	var s string
	o.pick(&s, keys...)
	return strings.TrimSpace(s)
}

var blockKinds = map[string]string{
	"p": Paragraph, "paragrafo": Paragraph, "parágrafo": Paragraph, "paragraph": Paragraph, "texto": Paragraph, "text": Paragraph,
	"h2": Subtitle, "subtitulo": Subtitle, "subtítulo": Subtitle, "subtitle": Subtitle, "secao": Subtitle, "seção": Subtitle, "section": Subtitle, "heading": Subtitle,
	"citacao": Quote, "citação": Quote, "quote": Quote,
	"verso": Verse, "versos": Verse, "verse": Verse, "poema": Verse, "poem": Verse,
	"lista": List, "list": List,
	"nota": Note, "note": Note,
}

// textBlocks splits plain text into paragraphs, subtitles and quotes.
func textBlocks(text string) []Block {
	var blocks []Block
	for _, part := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n\n") {
		part = strings.TrimSpace(part)
		switch {
		case part == "":
		case strings.HasPrefix(part, "## "), strings.HasPrefix(part, "### "):
			blocks = append(blocks, Block{Kind: Subtitle, Text: strings.TrimSpace(strings.TrimLeft(part, "# "))})
		case strings.HasPrefix(part, "> "):
			blocks = append(blocks, Block{Kind: Quote, Text: strings.TrimSpace(strings.TrimPrefix(part, "> "))})
		default:
			blocks = append(blocks, Block{Kind: Paragraph, Text: strings.Join(strings.Fields(part), " ")})
		}
	}
	return blocks
}

func chapterFrom(o object) Chapter {
	c := Chapter{Title: o.text("titulo", "título", "title", "nome", "name")}
	if text := o.text("texto", "text", "conteudo", "conteúdo", "content", "body"); text != "" {
		c.Blocks = append(c.Blocks, textBlocks(text)...)
	}
	var paragraphs []string
	if o.pick(&paragraphs, "paragrafos", "parágrafos", "paragraphs") {
		for _, p := range paragraphs {
			c.Blocks = append(c.Blocks, textBlocks(p)...)
		}
	}
	var blocks []object
	if o.pick(&blocks, "blocos", "blocks") {
		for _, b := range blocks {
			kind := blockKinds[strings.ToLower(b.text("tipo", "type", "kind"))]
			if kind == "" {
				kind = Paragraph
			}
			block := Block{Kind: kind, Text: b.text("texto", "text", "conteudo", "content")}
			b.pick(&block.Items, "itens", "items")
			if block.Text != "" || len(block.Items) > 0 {
				c.Blocks = append(c.Blocks, block)
			}
		}
	}
	return c
}

// FromJSON reads a book described in JSON (see JSONExample).
func FromJSON(data []byte, fallbackTitle string) (Book, error) {
	book := Book{Title: fallbackTitle}
	var chapters []object
	var root object
	if err := json.Unmarshal(data, &root); err == nil {
		if title := root.text("titulo", "título", "title"); title != "" {
			book.Title = title
		}
		book.Author = root.text("autor", "author")
		book.Language = root.text("idioma", "language", "lang")
		if !root.pick(&chapters, "capitulos", "capítulos", "chapters", "secoes", "seções", "sections") {
			// A single chapter written at the top level.
			if c := chapterFrom(root); len(c.Blocks) > 0 {
				c.Title = ""
				book.Chapters = append(book.Chapters, c)
			}
		}
	} else if err := json.Unmarshal(data, &chapters); err != nil {
		return book, errors.New("JSON inválido: " + err.Error())
	}
	for _, c := range chapters {
		if chapter := chapterFrom(c); chapter.Title != "" || len(chapter.Blocks) > 0 {
			book.Chapters = append(book.Chapters, chapter)
		}
	}
	if len(book.Chapters) == 0 {
		return book, errors.New("o JSON não tem capítulos nem texto")
	}
	return book, nil
}
