package handler

import (
	"log"
	"net/http"
	"sync"

	"atlas/pkg/config"
	"atlas/pkg/server"
)

var (
	srv    *server.Server
	initMu sync.Mutex
)

// getServer initializes once per instance, but only a success is kept: a
// transient database failure on a cold start must not answer 500 to every
// later request of the same instance (cron, webhook) until it is recycled.
func getServer() (*server.Server, error) {
	initMu.Lock()
	defer initMu.Unlock()
	if srv != nil {
		return srv, nil
	}
	cfg, err := config.Load("")
	if err != nil {
		log.Printf("[Vercel] Falha ao carregar configuracoes: %v", err)
		return nil, err
	}
	s, err := server.New(cfg)
	if err != nil {
		log.Printf("[Vercel] Falha ao inicializar servidor ATLAS: %v", err)
		return nil, err
	}
	srv = s
	return srv, nil
}

// Handler is the Vercel Serverless Function entrypoint.
func Handler(w http.ResponseWriter, r *http.Request) {
	s, err := getServer()
	if err != nil {
		http.Error(w, "Atlas Serverless Error: inicialização falhou; nova tentativa na próxima requisição.", http.StatusInternalServerError)
		return
	}
	s.ServeHTTP(w, r)
}
