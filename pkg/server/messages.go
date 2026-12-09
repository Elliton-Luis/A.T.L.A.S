package server

// Incoming Telegram messages: input extraction and routing to commands,
// pending confirmations, local fast paths or the AI.
import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"atlas/pkg/database"
	"atlas/pkg/documents"
	"atlas/pkg/nlu"
	"atlas/pkg/planner"
	"atlas/pkg/schedule"
	"atlas/pkg/scheduler"
	"atlas/pkg/telegram"
)

// reply sends a message and records it in the conversation history.
func (s *Server) reply(ctx context.Context, chatID int64, text string) {
	_ = s.tg.SendMessage(ctx, chatID, text)
	_ = s.db.RecordHistory(ctx, "assistant", text)
}

// answer records the user's message, then replies.
func (s *Server) answer(ctx context.Context, chatID int64, input, text string) {
	_ = s.db.RecordHistory(ctx, "user", input)
	s.reply(ctx, chatID, text)
}

func (s *Server) processIncomingMessage(ctx context.Context, msg *telegram.Message) {
	chatID := msg.Chat.ID
	// Immediate feedback ("typing…"); audio shows it after the transcript.
	if !isAudioMessage(msg) {
		_ = s.tg.SendChatAction(ctx, chatID, "typing")
	}

	inputText, transcript, ok := s.readInput(ctx, msg)
	if !ok {
		return
	}
	if transcript != "" {
		if err := s.tg.SendPlainMessage(ctx, chatID, "Transcrição: '"+transcript+"'"); err != nil {
			log.Printf("[Áudio] Não foi possível entregar a transcrição antes da ação")
			return
		}
		_ = s.tg.SendChatAction(ctx, chatID, "typing")
	}
	if inputText == "" || s.handleDatabaseReset(ctx, msg, transcript) {
		return
	}
	if sender := forwardedFrom(msg); sender != "" {
		inputText = fmt.Sprintf("[Mensagem Encaminhada de %s]: %s", sender, inputText)
	}

	// 1. Explicit commands.
	if strings.HasPrefix(inputText, "/") {
		_ = s.db.RecordHistory(ctx, "user", inputText)
		s.handleCommand(ctx, chatID, inputText)
		return
	}
	// 2. An answer to a pending question (yes/no, missing time, salary…).
	if s.handlePending(ctx, chatID, inputText) {
		return
	}
	// 3. Local understanding: zero tokens, instant.
	if s.handleLocally(ctx, chatID, inputText) {
		return
	}
	// 4. The AI.
	s.handleWithAI(ctx, chatID, inputText)
}

func isAudioMessage(msg *telegram.Message) bool {
	return msg.Voice != nil || msg.Audio != nil || msg.Document != nil && documents.IsAudio(msg.Document.FileName)
}

func forwardedFrom(msg *telegram.Message) string {
	if msg.ForwardSenderName != "" {
		return msg.ForwardSenderName
	}
	if msg.ForwardFrom != nil {
		return msg.ForwardFrom.FirstName
	}
	return ""
}

// readInput turns text, voice, audio files or documents into the text to
// handle. transcript is set for audio. ok is false when the message was
// already answered (errors, document analysis) or carries nothing usable.
func (s *Server) readInput(ctx context.Context, msg *telegram.Message) (input, transcript string, ok bool) {
	chatID := msg.Chat.ID
	switch {
	case msg.Text != "":
		return strings.TrimSpace(msg.Text), "", true
	case msg.Caption != "" && msg.Document == nil && msg.Audio == nil && msg.Voice == nil:
		return strings.TrimSpace(msg.Caption), "", true
	case msg.Voice != nil && msg.Voice.FileID != "":
		return s.transcribeInput(ctx, msg, func() (string, error) { return s.tg.DownloadVoiceFile(ctx, msg.Voice.FileID) },
			"⚠️ Erro ao receber áudio.", "⚠️ Erro na transcrição de voz.")
	case msg.Audio != nil && msg.Audio.FileID != "":
		return s.transcribeInput(ctx, msg, func() (string, error) { return s.tg.DownloadFileToTemp(ctx, msg.Audio.FileID, "atlas_audio_*") },
			"⚠️ Erro ao receber arquivo de áudio.", "⚠️ Erro na transcrição de áudio.")
	case msg.Document != nil && msg.Document.FileID != "":
		if documents.IsAudio(msg.Document.FileName) {
			return s.transcribeInput(ctx, msg, func() (string, error) { return s.tg.DownloadFileToTemp(ctx, msg.Document.FileID, "atlas_doc_audio_*") },
				"⚠️ Erro ao receber arquivo.", "⚠️ Erro na transcrição do áudio.")
		}
		doc := database.LastDocument{FileID: msg.Document.FileID, Name: msg.Document.FileName, Size: msg.Document.FileSize}
		if s.handleEbookDocument(ctx, chatID, doc, strings.TrimSpace(msg.Caption)) {
			return "", "", false
		}
		if documents.IsSupportedDocument(msg.Document.FileName) {
			s.analyzeDocument(ctx, msg)
			return "", "", false
		}
		_ = s.tg.SendMessage(ctx, chatID, "⚠️ Formato não suportado. Aceitos: Documentos (PDF, DOCX, XLSX, PPTX, ODT, ODS, ODP, EPUB, RTF, TXT, CSV, JSON, Markdown, código) e Áudios.")
		return "", "", false
	}
	return "", "", false
}

// transcribeInput downloads an audio, transcribes it and joins the caption.
func (s *Server) transcribeInput(ctx context.Context, msg *telegram.Message, download func() (string, error), downloadFailure, transcribeFailure string) (string, string, bool) {
	chatID := msg.Chat.ID
	path, err := download()
	if err != nil {
		log.Printf("[Erro] Download de áudio falhou: %v\n", err)
		_ = s.tg.SendMessage(ctx, chatID, downloadFailure)
		return "", "", false
	}
	defer os.Remove(path)
	text, err := s.sttClient.Transcribe(ctx, path)
	if err != nil {
		log.Printf("[Erro] Transcrição falhou: %v\n", err)
		_ = s.tg.SendMessage(ctx, chatID, transcribeFailure)
		return "", "", false
	}
	transcript := strings.TrimSpace(text)
	if msg.Caption != "" {
		return fmt.Sprintf("%s\n\n[Transcrição do Áudio]: %s", msg.Caption, transcript), transcript, true
	}
	return transcript, transcript, true
}

// analyzeDocument summarizes an uploaded document. Its contents are data,
// never input to the command dispatcher.
func (s *Server) analyzeDocument(ctx context.Context, msg *telegram.Message) {
	chatID := msg.Chat.ID
	name := msg.Document.FileName
	_ = s.tg.SendChatAction(ctx, chatID, "typing")
	_ = s.tg.SendMessage(ctx, chatID, fmt.Sprintf("📄 *Documento recebido:* `%s`\n_Lendo e estruturando síntese executiva..._", name))
	_ = s.tg.SendChatAction(ctx, chatID, "typing")

	path, err := s.tg.DownloadFileToTemp(ctx, msg.Document.FileID, "atlas_doc_*")
	if err != nil {
		log.Printf("[Erro] Download de documento falhou: %v\n", err)
		_ = s.tg.SendMessage(ctx, chatID, "⚠️ Erro ao receber documento.")
		return
	}
	defer os.Remove(path)
	extracted, err := documents.ExtractText(ctx, path, name, documents.DefaultMaxChars)
	if err != nil {
		log.Printf("[Erro] Extração de texto falhou: %v\n", err)
		_ = s.tg.SendMessage(ctx, chatID, fmt.Sprintf("⚠️ Erro ao processar o arquivo '%s': %v", name, err))
		return
	}
	prompt := fmt.Sprintf("Analise e elabore uma síntese executiva deste documento '%s':\n\n%s", name, extracted)
	if msg.Caption != "" {
		prompt = fmt.Sprintf("Documento '%s':\n%s\n\nInstrução do usuário: %s", name, extracted, msg.Caption)
	}
	res, err := s.nluClient.DeepAnalyze(ctx, prompt, nil)
	if err != nil || res == nil {
		_ = s.tg.SendMessage(ctx, chatID, "⚠️ Não foi possível analisar o documento.")
		return
	}
	s.recordTokens(ctx, res)
	summary := nlu.SanitizeHumanResponse(res.Text)
	if ebookSource(name) {
		summary += "\n\n_📚 Para converter em EPUB, envie /epub._"
	}
	s.reply(ctx, chatID, summary)
}

// recordTokens stores the AI usage of a deep or research analysis.
func (s *Server) recordTokens(ctx context.Context, res *nlu.APIResponse) {
	if res != nil && res.TotalTokens > 0 {
		_ = s.db.RecordTokenUsage(ctx, res.Provider, res.Model, res.PromptTokens, res.ComplTokens, res.TotalTokens)
	}
}

// handlePending answers a question the assistant asked before.
func (s *Server) handlePending(ctx context.Context, chatID int64, inputText string) bool {
	pending, err := s.db.GetPendingConfirmation(ctx, chatID)
	if err != nil || pending == nil {
		return false
	}
	var handled bool
	var reply string
	switch {
	case pending.Tipo == "briefing_horario":
		handled, reply = s.handleBriefingHour(ctx, chatID, inputText, pending)
	case pending.Tipo == "simular_compra":
		handled, reply = s.handlePurchaseSalary(ctx, chatID, inputText, pending)
	case strings.HasSuffix(pending.Tipo, "_lembrete"):
		handled, reply = true, s.handleReminderSlot(ctx, chatID, inputText, pending)
	case strings.HasSuffix(pending.Tipo, "_evento") && pending.Tipo != "substituir_evento":
		handled, reply = s.handleEventSlot(ctx, chatID, inputText, pending)
	case pending.Tipo == scheduler.PendingGoalCheckin:
		handled, reply = s.handleGoalAnswer(ctx, chatID, inputText, pending)
	case pending.Tipo == "planejar_dia":
		handled, reply = s.handlePendingPlan(ctx, chatID, inputText, pending)
	default:
		// Yes/no confirmations: the answer itself is not kept in history.
		if handled, reply = s.handlePendingConfirmation(ctx, chatID, inputText, pending); handled {
			s.reply(ctx, chatID, reply)
		}
		return handled
	}
	if handled {
		s.answer(ctx, chatID, inputText, reply)
	}
	return handled
}

// handleLocally resolves common requests without the AI: fast-path phrases
// (confirmed by the AI when available), briefing composition, automations.
func (s *Server) handleLocally(ctx context.Context, chatID int64, inputText string) bool {
	// Goals first: "meta: ler a liturgia todo dia" also looks like an automation.
	if request, ok := parseGoalRequest(inputText, time.Now().In(s.cfg.Location)); ok {
		s.answer(ctx, chatID, inputText, s.createGoal(ctx, request))
		return true
	}
	if reply, ok := s.goalDone(ctx, inputText); ok {
		s.answer(ctx, chatID, inputText, reply)
		return true
	}
	if command, ok := matchFastPath(inputText); ok && s.confirmLocalCommand(ctx, inputText, command) {
		if task, isTask := strings.CutPrefix(command, "/feito "); isTask {
			if reply, handled := s.spokenTaskCompletion(ctx, task); handled {
				s.answer(ctx, chatID, inputText, reply)
				return true
			}
		} else {
			_ = s.db.RecordHistory(ctx, "user", inputText)
			s.handleCommand(ctx, chatID, command)
			return true
		}
	}
	if reply, handled := s.handleSimpleBriefing(ctx, chatID, inputText); handled {
		s.answer(ctx, chatID, inputText, reply)
		return true
	}
	if reply, handled := s.handleAutomation(ctx, inputText); handled {
		s.answer(ctx, chatID, inputText, reply)
		return true
	}
	return false
}

// handleWithAI interprets the message with the AI and runs the result.
func (s *Server) handleWithAI(ctx context.Context, chatID int64, inputText string) {
	_ = s.tg.SendChatAction(ctx, chatID, "typing")
	history, _ := s.db.GetRecentHistory(ctx, s.cfg.HistoryLimit)
	_ = s.db.RecordHistory(ctx, "user", inputText)
	memories, _ := s.db.GetAllUserMemories(ctx)
	latestIdeia, _ := s.db.GetLatestActiveIdeia(ctx)
	activeEvents, _ := s.db.ActiveEvents(ctx)
	routines, _ := s.db.GetAllRoutines(ctx)
	routineCategories := map[int64]string{}
	for _, routine := range routines {
		routineCategories[routine.ID] = scheduler.RoutineKind(routine)
	}
	tasks, _ := s.db.DailyTasks(ctx, s.today())
	briefingItems, _ := s.briefingIntentContext(ctx)

	now := database.FormatDateTime(time.Now().In(s.cfg.Location))
	intent, err := s.nluClient.ParseIntent(ctx, inputText, now, history, memories, latestIdeia, activeEvents, nlu.IntentContext{Routines: routines, RoutineCategories: routineCategories, Tasks: tasks, Briefing: briefingItems})
	if err != nil {
		log.Printf("[Erro NLU] %v\n", err)
		s.reply(ctx, chatID, nlu.FailureMessage(err))
		return
	}
	if intent.TotalTokens > 0 {
		_ = s.db.RecordTokenUsage(ctx, intent.ProvedorUsado, intent.ModeloUsado, intent.PromptTokens, intent.CompletionTokens, intent.TotalTokens)
	}
	// Durations come from the user's words, never from the model's guess.
	if err := applySpokenDuration(intent, inputText); err != nil {
		s.reply(ctx, chatID, "⚠️ "+err.Error())
		return
	}
	if s.answerInDepth(ctx, chatID, intent, inputText, history) {
		return
	}
	s.reply(ctx, chatID, nlu.SanitizeHumanResponse(s.intentReply(ctx, chatID, intent, inputText, latestIdeia)))
}

func applySpokenDuration(intent *nlu.IntentResult, inputText string) error {
	if intent.Acao == "planejar_dia" {
		minutes, _, found, err := planner.ParseDuration(inputText)
		if err != nil {
			return err
		}
		intent.DuracaoMin = 0
		if found {
			intent.DuracaoMin = minutes
		}
	}
	if intent.Tipo == "evento" || intent.Acao == "alterar_evento" {
		clock := intent.Horario
		if clock == "" && len(intent.HorarioOficial) >= 16 {
			clock = intent.HorarioOficial[11:16]
		}
		minutes, found, err := schedule.ExtractDuration(inputText, clock, false)
		if err != nil {
			return err
		}
		intent.DuracaoMin = 0
		if found {
			intent.DuracaoMin = minutes
		}
	}
	return nil
}

var researchPhrases = []string{"faça uma pesquisa", "fazer uma pesquisa", "traga artigos", "trazer artigos", "dossiê", "dossie", "estudo completo", "resumo aprofundado", "pesquise sobre"}

func isResearchRequest(intent *nlu.IntentResult, inputText string) bool {
	lower := strings.ToLower(inputText)
	if intent.Complexidade == "pesquisa" || intent.Tipo == "pesquisa" || strings.HasPrefix(lower, "pesquise") || strings.HasPrefix(lower, "pesquisa") {
		return true
	}
	for _, phrase := range researchPhrases {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

// answerInDepth handles conversations that need research or heavy analysis.
func (s *Server) answerInDepth(ctx context.Context, chatID int64, intent *nlu.IntentResult, inputText string, history []database.ChatMessage) bool {
	if intent.Tipo != "conversa" && intent.Tipo != "pesquisa" {
		return false
	}
	var res *nlu.APIResponse
	var err error
	switch {
	case isResearchRequest(intent, inputText):
		_ = s.tg.SendMessage(ctx, chatID, "🔬 *Pesquisa e síntese aprofundada*\n\nOrganizando a análise dentro dos limites do provedor.")
		if res, err = s.nluClient.ResearchAnalyze(ctx, inputText, history); err != nil {
			log.Printf("[Erro Modo Pesquisa] %v\n", err)
			_ = s.tg.SendMessage(ctx, chatID, "⚠️ Houve uma instabilidade no processamento da pesquisa.")
			return true
		}
	case intent.Complexidade == "pesada":
		_ = s.tg.SendMessage(ctx, chatID, fmt.Sprintf("⏳ *Esta solicitação exige análise aprofundada.* Acionando o núcleo de processamento inteligente da NVIDIA (Nemotron)...\n\nEnquanto isso, uma curiosidade aleatória para você:\n🦩 _%s_", nlu.RandomCuriosity()))
		if res, err = s.nluClient.DeepAnalyze(ctx, inputText, history); err != nil {
			log.Printf("[Erro NVIDIA Heavy] %v\n", err)
			_ = s.tg.SendMessage(ctx, chatID, "⚠️ Houve uma instabilidade momentânea na análise da NVIDIA.")
			return true
		}
	default:
		return false
	}
	s.recordTokens(ctx, res)
	s.reply(ctx, chatID, nlu.SanitizeHumanResponse(res.Text))
	return true
}

// intentReply executes what the AI understood and returns the reply.
func (s *Server) intentReply(ctx context.Context, chatID int64, intent *nlu.IntentResult, inputText string, latestIdeia *database.Ideia) string {
	switch intent.Tipo {
	case "sequencia":
		return s.executeSequence(ctx, intent.Acoes)
	case "ideia":
		return s.saveIdea(ctx, intent)
	case "adicionar_ideia":
		return s.appendIdea(ctx, intent, latestIdeia)
	case "lembrar_fato":
		if intent.ChaveMemoria == "" || intent.ValorMemoria == "" {
			return "🧠 Fato anotado em sua memória permanente."
		}
		_ = s.db.SaveUserMemory(ctx, intent.ChaveMemoria, intent.ValorMemoria)
		if intent.Resposta != "" {
			return intent.Resposta
		}
		return fmt.Sprintf("🧠 *Informação Gravada com Sucesso!*\nGuarde isto com prioridade: *%s* = %s", intent.ChaveMemoria, intent.ValorMemoria)
	case "esquecer_fato":
		if intent.ChaveMemoria == "" {
			return "Memória atualizada."
		}
		_ = s.db.DeleteUserMemory(ctx, intent.ChaveMemoria)
		return fmt.Sprintf("🧠 A informação sobre *'%s'* foi esquecida e removida da sua memória.", intent.ChaveMemoria)
	case "evento":
		if adjustmentRequest(inputText) {
			return s.alterEvents(ctx, intent, inputText)
		}
		return s.startEvent(ctx, chatID, intent, inputText)
	case "objetivo":
		return s.saveGoalIntent(ctx, intent)
	case "acao_programada":
		return s.saveScheduledAction(ctx, intent)
	case "lembrete_diario", "lembrete":
		return s.reminderFromText(ctx, chatID, intent, inputText)
	case "acao":
		switch intent.Acao {
		case "simular_compra", "definir_salario":
			return s.purchaseAction(ctx, chatID, intent)
		case "alterar_evento":
			return s.alterEvents(ctx, intent, inputText)
		case "planejar_dia":
			return s.startDayPlan(ctx, chatID, intent)
		case "exportar_pdf":
			return s.exportPDF(ctx, chatID, intent)
		}
		return s.executeAppAction(ctx, intent)
	case "conversa", "pesquisa":
		if intent.Resposta == "" {
			return "Entendido. Como posso prosseguir com isso?"
		}
		return intent.Resposta
	}
	return "Não reconheci uma ação disponível para esse pedido. Nada foi executado. Consulte /capacidades."
}
