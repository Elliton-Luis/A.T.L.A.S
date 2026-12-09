package server

// PDF/JSON to EPUB. A PDF or JSON sent with the caption "epub" is converted
// right away; a book in JSON needs no caption; any other PDF is summarized
// as before and kept as the last document, so "/epub" converts it later.
import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"atlas/pkg/database"
	"atlas/pkg/epub"
	"atlas/pkg/synonyms"
	"atlas/pkg/tools"
)

// telegramDownloadLimit is the Bot API limit for getFile.
const telegramDownloadLimit = 20 << 20

var (
	ebookWords   = regexp.MustCompile(`\b(e-?pub|e-?books?|livro digital|kindle|kobo|e-?reader|leitor digital)\b`)
	jsonBookKeys = regexp.MustCompile(`"(capitulos|capítulos|chapters)"\s*:`)
	unsafeName   = regexp.MustCompile(`[^\p{L}\p{N} ._-]+`)
)

// wantsEPUB recognizes "epub", "converte pra ebook", "manda pro kindle".
func wantsEPUB(text string) bool {
	return ebookWords.MatchString(synonyms.RemoveAccents(strings.ToLower(text)))
}

func ebookSource(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".pdf" || ext == ".json"
}

// handleEbookDocument converts an uploaded file when that is what the user
// wants. It reports false to let the document be summarized instead.
func (s *Server) handleEbookDocument(ctx context.Context, chatID int64, doc database.LastDocument, caption string) bool {
	if !ebookSource(doc.Name) {
		return false
	}
	_ = s.db.SaveLastDocument(ctx, chatID, doc)
	if wantsEPUB(caption) {
		s.reply(ctx, chatID, s.convertToEPUB(ctx, chatID, doc))
		return true
	}
	if strings.EqualFold(filepath.Ext(doc.Name), ".json") && caption == "" && doc.Size < telegramDownloadLimit {
		path, err := s.tg.DownloadFileToTemp(ctx, doc.FileID, "atlas_json_*")
		if err != nil {
			return false
		}
		defer os.Remove(path)
		if data, _ := os.ReadFile(path); jsonBookKeys.Match(data) {
			s.reply(ctx, chatID, s.buildEPUB(ctx, chatID, doc, path))
			return true
		}
	}
	return false
}

// convertToEPUB builds the EPUB, sends it, and returns the reply text.
func (s *Server) convertToEPUB(ctx context.Context, chatID int64, doc database.LastDocument) string {
	if doc.Size > telegramDownloadLimit {
		return fmt.Sprintf("⚠️ *%s* tem %.0f MB. O Telegram só deixa bots baixarem arquivos de até 20 MB.", doc.Name, float64(doc.Size)/(1<<20))
	}
	_ = s.tg.SendChatAction(ctx, chatID, "upload_document")
	_ = s.tg.SendMessage(ctx, chatID, fmt.Sprintf("📚 Convertendo *%s* para EPUB…", doc.Name))
	path, err := s.tg.DownloadFileToTemp(ctx, doc.FileID, "atlas_ebook_*")
	if err != nil {
		log.Printf("[EPUB] download: %v", err)
		return "⚠️ Não consegui baixar o arquivo do Telegram. Envie de novo."
	}
	defer os.Remove(path)
	return s.buildEPUB(ctx, chatID, doc, path)
}

// buildEPUB converts the downloaded file at path, sends the EPUB, and
// returns the reply text.
func (s *Server) buildEPUB(ctx context.Context, chatID int64, doc database.LastDocument, path string) string {
	// Vercel stops the function at 60 s: whatever the download took, leave
	// time to write and upload the result.
	budget := 40 * time.Second
	if deadline, ok := ctx.Deadline(); ok {
		budget = max(time.Until(deadline)-15*time.Second, 5*time.Second)
	}
	work, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	title := epub.TitleFromFileName(doc.Name)
	var book epub.Book
	var err error
	if strings.EqualFold(filepath.Ext(doc.Name), ".json") {
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return "⚠️ Não consegui ler o JSON."
		}
		book, err = epub.FromJSON(data, title)
		if err != nil {
			return fmt.Sprintf("⚠️ %v.\n\nFormato aceito:\n```\n%s\n```", err, epub.JSONExample)
		}
	} else {
		book, err = epub.FromPDF(work, path, title)
		if errors.Is(err, epub.ErrNoText) {
			return "⚠️ " + err.Error() + ". Para livros escaneados, use o pdf_epub completo no computador."
		}
		if err != nil {
			log.Printf("[EPUB] %s: %v", doc.Name, err)
			return "⚠️ " + err.Error() + "."
		}
	}

	dir, err := os.MkdirTemp("", "atlas_epub_*")
	if err != nil {
		return "⚠️ Falha ao preparar o arquivo EPUB."
	}
	defer os.RemoveAll(dir)
	name := strings.TrimSpace(unsafeName.ReplaceAllString(book.Title, ""))
	if len([]rune(name)) > 80 {
		name = string([]rune(name)[:80])
	}
	if name == "" {
		name = "livro"
	}
	out := filepath.Join(dir, name+".epub")
	file, err := os.Create(out)
	if err != nil {
		return "⚠️ Falha ao preparar o arquivo EPUB."
	}
	if err := epub.Write(file, book); err != nil {
		file.Close()
		return "⚠️ Falha ao gerar o EPUB: " + err.Error()
	}
	file.Close()
	caption := []rune("📚 " + book.Title)
	if len(caption) > 200 { // Telegram refuses captions over 1024 characters
		caption = append(caption[:199], '…')
	}
	if err := s.tg.SendDocument(ctx, chatID, out, string(caption)); err != nil {
		log.Printf("[EPUB] envio: %v", err)
		return "⚠️ O EPUB foi gerado, mas o envio pelo Telegram falhou. Tente /epub de novo."
	}
	chapters, blocks, words := book.Stats()
	reply := fmt.Sprintf("✅ *EPUB pronto:* %s\n%d capítulo(s), %d bloco(s), %d palavras.", book.Title, chapters, blocks, words)
	if !strings.EqualFold(filepath.Ext(doc.Name), ".json") {
		reply += "\n_Conversão leve: texto do PDF, sem OCR nem imagens. Capítulos e parágrafos são deduzidos; confira tabelas e livros em duas colunas._"
	}
	return reply
}

// epubTool converts the last PDF or JSON sent ("/epub", "converte pra epub").
func (s *Server) epubTool(ctx context.Context, _ tools.Input) (string, error) {
	chatID := s.cfg.TelegramChatID
	doc, err := s.db.GetLastDocument(ctx, chatID)
	if err != nil {
		return "", err
	}
	if doc == nil {
		return "📚 *PDF ou JSON → EPUB*\n\nEnvie o arquivo com a legenda *epub*. Um PDF enviado sem legenda é resumido, e depois `/epub` o converte.\n\nJSON de livro (convertido mesmo sem legenda):\n```\n" + epub.JSONExample + "\n```", nil
	}
	return s.convertToEPUB(ctx, chatID, *doc), nil
}

func (s *Server) ebookTools() []tools.Tool {
	return []tools.Tool{{
		Name: "converter_epub", Aliases: []string{"epub", "gerar_epub", "pdf_para_epub", "json_para_epub", "ebook"},
		Commands: []string{"/epub", "/ebook"},
		Run:      s.epubTool,
	}}
}
