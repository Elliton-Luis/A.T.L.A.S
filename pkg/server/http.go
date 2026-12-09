package server

// HTTP endpoints: health, Telegram webhook, cron tick and calendar feed.
import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"atlas/pkg/calendar"
	"atlas/pkg/telegram"
)

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" && r.URL.Path != "/api" {
		http.NotFound(w, r)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ATLAS — Assistente Pessoal Executivo e Socratico (Go)"))
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"online","system":"atlas"}`))
}

func (s *Server) handleCronTick(w http.ResponseWriter, r *http.Request) {
	if s.cfg.CronSecret != "" {
		token := r.URL.Query().Get("token")
		if token == "" {
			token = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		}
		if subtle.ConstantTimeCompare([]byte(token), []byte(s.cfg.CronSecret)) != 1 {
			http.Error(w, "Unauthorized cron access", http.StatusUnauthorized)
			return
		}
	}

	if s.engine != nil {
		s.engine.Tick(r.Context())
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	nowStr := time.Now().In(s.cfg.Location).Format(time.RFC3339)
	_, _ = w.Write([]byte(fmt.Sprintf(`{"status":"ok","time":"%s"}`, nowStr)))
}

func (s *Server) handleWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	// 1. Validação de Segurança do Token Secreto do Webhook
	if strings.TrimSpace(s.cfg.TelegramSecretToken) == "" || s.cfg.TelegramChatID == 0 {
		http.Error(w, "Webhook não configurado", http.StatusServiceUnavailable)
		return
	}
	receivedToken := r.Header.Get("X-Telegram-Bot-Api-Secret-Token")
	if subtle.ConstantTimeCompare([]byte(s.cfg.TelegramSecretToken), []byte(receivedToken)) != 1 {
		log.Println("[Segurança] Tentativa de acesso ao webhook com secret token inválido.")
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	var update telegram.Update
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&update); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	if update.Message == nil {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK"))
		return
	}

	msg := update.Message
	chatID := msg.Chat.ID

	// 2. Validação Estrita de Whitelist do Usuário
	if chatID != s.cfg.TelegramChatID {
		log.Printf("[Segurança] Mensagem ignorada de chat_id não autorizado: %d\n", chatID)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK"))
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 55*time.Second)
	defer cancel()
	key := fmt.Sprintf("telegram:%d:%d", chatID, update.UpdateID)
	claimed, err := s.db.ClaimExecution(ctx, key)
	if err != nil {
		http.Error(w, "Falha ao registrar mensagem", http.StatusServiceUnavailable)
		return
	}
	if !claimed {
		w.WriteHeader(http.StatusOK)
		return
	}

	s.processIncomingMessage(ctx, msg)
	if err := s.db.FinishExecution(ctx, key); err != nil {
		log.Printf("[Webhook] Registro %s: %v", key, err)
	}

	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("OK"))
}

func (s *Server) handleCalendarICS(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" || (s.cfg.CalendarToken != "" && subtle.ConstantTimeCompare([]byte(token), []byte(s.cfg.CalendarToken)) != 1) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	events, err := s.db.ActiveEvents(r.Context())
	if err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	icsData := calendar.GenerateICS(events, s.cfg.Location)
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", "inline; filename=atlas_agenda.ics")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(icsData))
}
