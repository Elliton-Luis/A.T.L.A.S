package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"atlas/pkg/config"
	"atlas/pkg/crawler"
	"atlas/pkg/database"
	"atlas/pkg/email"
	"atlas/pkg/hud"
	"atlas/pkg/interpreter"
	"atlas/pkg/nlu"
	"atlas/pkg/scheduler"
	"atlas/pkg/sonar"
	"atlas/pkg/stt"
	"atlas/pkg/swarm"
	"atlas/pkg/telegram"
	"atlas/pkg/tools"
)

type Server struct {
	cfg         *config.Config
	db          *database.DB
	tg          *telegram.Client
	sttClient   *stt.Client
	nluClient   *nlu.Client
	engine      *scheduler.Engine
	hudHandler  *hud.Handler
	sonarClient *sonar.Client
	interpreter *interpreter.Runner
	crawler     *crawler.Crawler
	swarm       *swarm.Orchestrator
	emailReader emailReader
	mux         *http.ServeMux

	tools     *tools.Registry
	toolsOnce sync.Once
}

// New initializes all ATLAS modules and registers standard routes.
func New(cfg *config.Config) (*Server, error) {
	if cfg.Location == nil {
		cfg.Location = time.Local
	}

	db, err := database.Open(cfg.DBPath, cfg.TursoDatabaseURL, cfg.TursoAuthToken)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	tg := telegram.NewClient(cfg.TelegramBotToken)
	sttClient := stt.NewClient(cfg.GroqAPIKey)
	nluClient := nlu.NewClient(cfg.GroqAPIKey, cfg.NvidiaAPIKey, cfg.NvidiaModel, cfg.MaxTokensQuick, cfg.MaxTokensHeavy, cfg.MaxTokensResearch)
	engine := scheduler.NewEngine(cfg, db, tg, nluClient)
	hudHandler := hud.NewHandler(cfg, db)
	sonarClient := sonar.NewClient(cfg.SonarBridgeURL, cfg.SonarBridgeToken, cfg.SonarCLIPath, cfg.ProjectsDir)
	interpreterRunner := interpreter.NewRunner(sonarClient)
	webCrawler := crawler.New()
	swarmOrch := swarm.NewOrchestrator(nluClient)
	emailReader := email.NewReader(email.Config{
		Host:     cfg.IMAPHost,
		Port:     cfg.IMAPPort,
		User:     cfg.IMAPUser,
		Password: cfg.IMAPPass,
	})

	s := &Server{
		cfg:         cfg,
		db:          db,
		tg:          tg,
		sttClient:   sttClient,
		nluClient:   nluClient,
		engine:      engine,
		hudHandler:  hudHandler,
		sonarClient: sonarClient,
		interpreter: interpreterRunner,
		crawler:     webCrawler,
		swarm:       swarmOrch,
		emailReader: emailReader,
		mux:         http.NewServeMux(),
	}

	s.registerRoutes()
	engine.ExecuteAction = s.executeScheduledAction
	engine.DailyContent = s.dailyContent
	nluClient.SetCapabilitySource(s.capabilityRuntime)
	return s, nil
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("/", s.handleRoot)
	s.mux.HandleFunc("/health", s.handleHealth)
	s.mux.HandleFunc("/webhook", s.handleWebhook)
	s.mux.HandleFunc("/api/webhook", s.handleWebhook)

	// Cron endpoint for serverless (Vercel cron, cron-job.org)
	s.mux.HandleFunc("/api/cron/tick", s.handleCronTick)
	s.mux.HandleFunc("/cron/tick", s.handleCronTick)

	// HUD visual routes
	s.mux.HandleFunc("/hud", s.hudHandler.ServeHUD)
	s.mux.HandleFunc("/api/hud/data", s.hudHandler.HandleDataAPI)
	s.mux.HandleFunc("/api/hud/routine/toggle", s.hudHandler.HandleToggleRoutine)
	s.mux.HandleFunc("/api/hud/event/complete", s.hudHandler.HandleCompleteEvent)

	// Calendar iCal RFC 5545 feed
	s.mux.HandleFunc("/calendar.ics", s.handleCalendarICS)
	// Private briefing pages, served from the stored snapshot (no git push).
	s.mux.HandleFunc("/briefing/", s.handleBriefingPage)
	s.mux.HandleFunc("/feed.ics", s.handleCalendarICS)
}

// ServeHTTP delegates request handling to the internal multiplexer.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

// StartScheduler starts background goroutines for continuous binary mode.
func (s *Server) StartScheduler(ctx context.Context) {
	if s.engine != nil {
		s.engine.Start(ctx)
	}
}

// Close releases any persistent database resources.
func (s *Server) Close() error {
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

func (s *Server) getPublicURL() string {
	url := strings.TrimSpace(s.cfg.PublicURL)
	if url == "" || strings.Contains(url, "loca.lt") || strings.Contains(url, "localhost") {
		return "https://a-t-l-a-s.vercel.app"
	}
	return strings.TrimSuffix(url, "/")
}
