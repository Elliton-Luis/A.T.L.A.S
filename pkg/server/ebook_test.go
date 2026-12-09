package server

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"atlas/pkg/telegram"
	"atlas/pkg/tools"
)

// fakeTelegram serves one file and records what the bot sends back.
type fakeTelegram struct {
	mu        sync.Mutex
	file      string
	messages  []string
	documents []string
}

func (f *fakeTelegram) RoundTrip(r *http.Request) (*http.Response, error) {
	respond := func(body string) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{"Content-Type": {"application/json"}}, Request: r}, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case strings.HasSuffix(r.URL.Path, "/getFile"):
		return respond(`{"ok":true,"result":{"file_path":"documents/arquivo.bin"}}`)
	case strings.Contains(r.URL.Path, "/file/bot"):
		return respond(f.file)
	case strings.HasSuffix(r.URL.Path, "/sendDocument"):
		if err := r.ParseMultipartForm(1 << 20); err == nil {
			for _, files := range r.MultipartForm.File {
				f.documents = append(f.documents, files[0].Filename)
			}
		}
	case strings.HasSuffix(r.URL.Path, "/sendMessage"):
		body, _ := io.ReadAll(r.Body)
		f.messages = append(f.messages, string(body))
	}
	return respond(`{"ok":true,"result":{}}`)
}

func TestJSONBookIsConvertedToEPUBWithoutCaption(t *testing.T) {
	fake := &fakeTelegram{file: `{"titulo":"Diário de Leitura","autor":"Elliton","capitulos":[{"titulo":"Um","texto":"Primeiro.\n\nSegundo."}]}`}
	previous := http.DefaultTransport
	http.DefaultTransport = fake
	defer func() { http.DefaultTransport = previous }()
	s := automationServer(t)
	s.cfg.TelegramChatID = 42
	s.cfg.TelegramBotToken = "x"
	s.tg = telegram.NewClient("x")

	msg := &telegram.Message{Document: &telegram.Document{FileID: "f1", FileName: "diario.json", FileSize: 120}}
	msg.Chat.ID = 42
	s.processIncomingMessage(context.Background(), msg)
	if len(fake.documents) != 1 || fake.documents[0] != "Diário de Leitura.epub" {
		t.Fatalf("EPUB não enviado: %q / %q", fake.documents, fake.messages)
	}
	if last := fake.messages[len(fake.messages)-1]; !strings.Contains(last, "EPUB pronto") {
		t.Fatal(last)
	}

	// "/epub" later converts the same file again, from the stored ID.
	reply, ok := s.toolset().Reply(context.Background(), "converter_epub", tools.Input{})
	if !ok || !strings.Contains(reply, "EPUB pronto") || len(fake.documents) != 2 {
		t.Fatalf("%s (%v) %q", reply, ok, fake.documents)
	}
}

func TestEPUBRequestsAreRecognized(t *testing.T) {
	for _, text := range []string{"epub", "converte pra epub", "transforma em e-book", "manda pro Kindle", "gera o ebook desse pdf"} {
		if cmd, ok := matchFastPath(text); !ok || cmd != "/epub" {
			t.Errorf("%q => %q %v", text, cmd, ok)
		}
	}
	if cmd, ok := matchFastPath("o que é epub?"); ok && cmd == "/epub" {
		t.Error("pergunta sobre epub virou conversão")
	}
	if wantsEPUB("resuma este pdf") {
		t.Error("legenda comum tratada como pedido de EPUB")
	}
}
