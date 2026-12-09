package server

import (
	"log"
	"net/http"
	"strings"
	"time"

	"atlas/pkg/pages"
)

// handleBriefingPage serves /briefing/YYYY-MM-DD?k=<signature>: the day's
// briefing as a page, built from the stored snapshot. Without a valid
// signature it answers 404, revealing nothing about the page.
func (s *Server) handleBriefingPage(w http.ResponseWriter, r *http.Request) {
	date := strings.Trim(strings.TrimPrefix(r.URL.Path, "/briefing/"), "/")
	day, err := time.ParseInLocation("2006-01-02", date, s.cfg.Location)
	if r.Method != http.MethodGet || err != nil || !pages.ValidSignature(s.cfg.TelegramSecretToken, "briefing", date, r.URL.Query().Get("k")) {
		http.NotFound(w, r)
		return
	}
	sections, err := s.engine.BriefingPage(r.Context(), date)
	if err == nil && len(sections) == 0 && date == s.today() {
		// Today's page before any briefing was sent: compose it now.
		if _, buildErr := s.engine.BuildBriefing(r.Context(), date); buildErr == nil {
			sections, err = s.engine.BriefingPage(r.Context(), date)
		}
	}
	if err != nil {
		log.Printf("[Página briefing] %s: %v", date, err)
		http.Error(w, "Briefing indisponível no momento.", http.StatusServiceUnavailable)
		return
	}
	if len(sections) == 0 {
		http.Error(w, "Não há briefing guardado para esse dia.", http.StatusNotFound)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-store")
	_, _ = w.Write(pages.RenderBriefing(day, sections, pages.RenderOptions{OpenAll: r.URL.Query().Get("abrir") == "1", Signature: r.URL.Query().Get("k")}))
}
