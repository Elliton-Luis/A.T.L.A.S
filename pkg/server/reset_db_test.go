package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"atlas/pkg/telegram"
)

func TestPrivateBotResetRequiresFreshSingleUseCode(t *testing.T) {
	s := automationServer(t)
	s.cfg.TelegramChatID, s.cfg.TelegramSecretToken = 7, "test"
	ctx := context.Background()
	addExpense := func() {
		t.Helper()
		if err := s.db.InsertExpense(ctx, "2026-11-29", "café", "alimentação", 500); err != nil {
			t.Fatal(err)
		}
	}
	checkTotal := func(want int64) {
		t.Helper()
		if got, err := s.db.ExpenseTotal(ctx, "2026-11-29"); got != want || err != nil {
			t.Fatalf("gastos = %d, esperado %d: %v", got, want, err)
		}
	}
	addExpense()
	var reply string
	previous := http.DefaultTransport
	http.DefaultTransport = auditTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.telegram.org" {
			t.Fatalf("chamada externa inesperada: %s", r.URL.Host)
		}
		if strings.HasSuffix(r.URL.Path, "/sendMessage") {
			var payload struct{ Text string }
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			reply = payload.Text
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = previous })
	updateID := 0
	send := func(msg telegram.Message) string {
		t.Helper()
		updateID++
		reply = ""
		body, err := json.Marshal(telegram.Update{UpdateID: updateID, Message: &msg})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader(body))
		r.Header.Set("X-Telegram-Bot-Api-Secret-Token", "test")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatal(w.Code, w.Body.String())
		}
		return reply
	}
	msg := telegram.Message{Chat: telegram.Chat{ID: 7, Type: "private"}, From: &telegram.User{ID: 7}, Date: time.Now().Unix(), Text: "Atlas, zera o banco de dados"}
	getConfirmation := func() string {
		t.Helper()
		_, command, ok := strings.Cut(send(msg), "\n")
		if !ok || !strings.HasPrefix(command, "/confirmar_reset ") {
			t.Fatal(reply)
		}
		return command
	}
	command := getConfirmation()
	checkTotal(500)
	confirmation := msg
	confirmation.Text = command
	confirmation.ForwardOrigin = json.RawMessage(`{"type":"hidden_user"}`)
	send(confirmation)
	checkTotal(500)
	confirmation.ForwardOrigin = nil
	confirmation.Chat.Type = "group"
	send(confirmation)
	checkTotal(500)
	confirmation.Chat.Type = "private"
	if _, err := s.db.Exec(`UPDATE execucoes SET criado_em=datetime('now', '-6 minutes') WHERE chave='maintenance:reset:7'`); err != nil {
		t.Fatal(err)
	}
	if got := send(confirmation); !strings.Contains(got, "expirado") {
		t.Fatal(got)
	}
	checkTotal(500)
	confirmation.Text = getConfirmation()
	if got := send(confirmation); !strings.Contains(got, "Banco zerado") {
		t.Fatal(got)
	}
	checkTotal(0)
	if routines, err := s.db.GetAllRoutines(ctx); err != nil || len(routines) != 3 {
		t.Fatalf("rotinas padrão: %v, %v", routines, err)
	}
	addExpense()
	send(confirmation)
	checkTotal(500)
}
