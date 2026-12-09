package nlu

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"atlas/pkg/capabilities"
	"atlas/pkg/database"
	"atlas/pkg/pool"
	"atlas/pkg/schedule"
)

type Client struct {
	groqPool          *pool.KeyPool
	groqModel         string
	nvidiaPool        *pool.KeyPool
	nvidiaModel       string
	maxTokensQuick    int
	maxTokensHeavy    int
	maxTokensResearch int
	httpClient        *http.Client
	capabilitySource  func() capabilities.Runtime
}

// SetCapabilitySource is wired once at server construction; no secrets enter prompts.
func (c *Client) SetCapabilitySource(source func() capabilities.Runtime) { c.capabilitySource = source }
func (c *Client) HasProvider() bool                                      { return !c.groqPool.IsEmpty() || !c.nvidiaPool.IsEmpty() }
func (c *Client) capabilityPrompt() string {
	runtime := capabilities.Runtime{AI: c.HasProvider(), Voice: !c.groqPool.IsEmpty()}
	if c.capabilitySource != nil {
		runtime = c.capabilitySource()
	}
	return capabilities.Prompt(runtime)
}

type IntentResult struct {
	Despesas                  []ExpenseInput       `json:"despesas,omitempty"`
	Salario                   *float64             `json:"salario,omitempty"`
	Gastos                    *float64             `json:"gastos,omitempty"`
	Dividas                   *float64             `json:"dividas,omitempty"`
	CustoItem                 *float64             `json:"custo_item,omitempty"`
	Alteracoes                []database.EventEdit `json:"alteracoes,omitempty"`
	DiaOrigem                 *int                 `json:"dia_origem,omitempty"`
	HorarioOrigem             string               `json:"horario_origem,omitempty"`
	Secoes                    []string             `json:"secoes,omitempty"`
	Periodo                   string               `json:"periodo,omitempty"`
	DuracaoMin                int                  `json:"duracao_min,omitempty"`
	Tarefas                   []string             `json:"tarefas,omitempty"`
	Data                      string               `json:"data,omitempty"`
	Acoes                     []ActionStep         `json:"acoes,omitempty"`
	Tipo                      string               `json:"tipo"`           // acao, evento, ideia, adicionar_ideia, lembrar_fato, esquecer_fato, objetivo, lembrete_diario, conversa
	Acao                      string               `json:"acao,omitempty"` // apagar_rotina, alterar_rotina, toggle_rotina, concluir_evento, apagar_evento, atualizar_meta, fazer_backup, listar_agenda, listar_lembretes
	ID                        int64                `json:"id,omitempty"`
	Termo                     string               `json:"termo,omitempty"`
	Progresso                 int                  `json:"progresso,omitempty"`
	Complexidade              string               `json:"complexidade,omitempty"` // "simples" ou "pesada"
	Titulo                    string               `json:"titulo,omitempty"`
	Conteudo                  string               `json:"conteudo,omitempty"`
	SumaIdeia                 string               `json:"suma_ideia,omitempty"`
	PerguntaSocratica         string               `json:"pergunta_socratica,omitempty"`
	ChaveMemoria              string               `json:"chave_memoria,omitempty"`
	ValorMemoria              string               `json:"valor_memoria,omitempty"`
	Descricao                 string               `json:"descricao,omitempty"`
	Frequencia                string               `json:"frequencia,omitempty"`  // "pontual", "diario", "semanal", "mensal"
	DiaSemana                 *int                 `json:"dia_semana,omitempty"`  // 0=Domingo, 1=Segunda, ..., 6=Sábado
	DiasSemana                []int                `json:"dias_semana,omitempty"` // Múltiplos dias da semana (0=Dom a 6=Sáb) para semanas com exceções
	DiaMes                    *int                 `json:"dia_mes,omitempty"`     // 1 a 31
	HorarioOficial            string               `json:"horario_oficial,omitempty"`
	EstimativaDeslocamentoMin *int                 `json:"estimativa_deslocamento_min,omitempty"`
	EstimativaPreparoMin      *int                 `json:"estimativa_preparo_min,omitempty"`
	Prazo                     string               `json:"prazo,omitempty"`
	IntervaloHoras            int                  `json:"intervalo_horas,omitempty"` // goal check-in interval
	Resposta                  string               `json:"resposta,omitempty"`
	Horario                   string               `json:"horario,omitempty"`
	Nome                      string               `json:"nome,omitempty"`
	Mensagem                  string               `json:"mensagem,omitempty"`
	URL                       string               `json:"url,omitempty"`
	SubstituirEventoID        int64                `json:"substituir_evento_id,omitempty"`
	DiaVencimento             int                  `json:"dia_vencimento,omitempty"`
	Valor                     float64              `json:"valor,omitempty"`
	Categoria                 string               `json:"categoria,omitempty"`

	// Token usage telemetry
	PromptTokens     int    `json:"-"`
	CompletionTokens int    `json:"-"`
	TotalTokens      int    `json:"-"`
	ProvedorUsado    string `json:"-"`
	ModeloUsado      string `json:"-"`
}

type ExpenseInput struct {
	Descricao string `json:"descricao"`
	Valor     string `json:"valor"`
	Categoria string `json:"categoria,omitempty"`
	Data      string `json:"data,omitempty"`
}

type ActionStep struct {
	Acao   string `json:"acao"`
	Termo  string `json:"termo,omitempty"`
	Titulo string `json:"titulo,omitempty"`
}

type IntentContext struct {
	Routines          []database.RotinaProativa
	RoutineCategories map[int64]string
	Tasks             []database.DailyTask
	Briefing          []ActionStep
}

var Curiosidades = []string{
	"Você sabia que os flamingos nascem cinzas e só ficam cor-de-rosa porque se alimentam de algas e camarões ricos em carotenoides?",
	"Você sabia que o mel puro é o único alimento da Terra que nunca estraga? Potes de 3.000 anos achados no Egito continuam perfeitamente comestíveis.",
	"Você sabia que os polvos possuem três corações, sangue azul e que dois terços dos seus neurônios ficam espalhados nos próprios tentáculos?",
	"Você sabia que as lontras-marinhas dormem de mãos dadas na água para que a correnteza não as separe durante o sono?",
	"Você sabia que a cada dois minutos tiramos mais fotos no mundo do que toda a humanidade tirou ao longo de todo o século XIX?",
	"Você sabia que o tubarão-da-groenlândia pode viver mais de 400 anos, o que significa que alguns vivos hoje nasceram antes da Revolução Industrial?",
	"Você sabia que as árvores compartilham nutrientes e se avisam sobre pragas no subsolo usando uma rede de fungos conhecida como 'Wood Wide Web'?",
}

func RandomCuriosity() string {
	idx := time.Now().UnixNano() % int64(len(Curiosidades))
	if idx < 0 {
		idx = -idx
	}
	return Curiosidades[idx]
}

type ChatMessagePayload struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatCompletionRequest struct {
	Model            string               `json:"model"`
	Messages         []ChatMessagePayload `json:"messages"`
	Temperature      float64              `json:"temperature"`
	MaxTokens        int                  `json:"max_tokens"`
	Structured       bool                 `json:"-"`
	ResponseFormat   *ResponseFormat      `json:"response_format,omitempty"`
	ReasoningEffort  string               `json:"reasoning_effort,omitempty"`
	ReasoningFormat  string               `json:"reasoning_format,omitempty"`
	IncludeReasoning *bool                `json:"include_reasoning,omitempty"`
}

type ResponseFormat struct {
	Type string `json:"type"`
}

type ChatCompletionResponse struct {
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Role      string `json:"role"`
			Content   string `json:"content"`
			Reasoning string `json:"reasoning,omitempty"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

type APIResponse struct {
	Text         string
	Provider     string
	Model        string
	PromptTokens int
	ComplTokens  int
	TotalTokens  int
}

func NewClient(groqKeys, nvidiaKeys, nvidiaModel string, maxTokensQuick, maxTokensHeavy, maxTokensResearch int) *Client {
	if nvidiaModel == "" {
		nvidiaModel = "meta/llama-3.2-90b-vision-instruct"
	}
	if maxTokensHeavy <= 0 || maxTokensHeavy > 400 {
		maxTokensHeavy = 350
	}
	if maxTokensQuick <= 0 {
		maxTokensQuick = 300
	}
	if maxTokensResearch <= 0 || maxTokensResearch > 800 {
		maxTokensResearch = 500
	}
	return &Client{
		groqPool:          pool.New(groqKeys),
		groqModel:         "qwen/qwen3.8-27b",
		nvidiaPool:        pool.New(nvidiaKeys),
		nvidiaModel:       nvidiaModel,
		maxTokensQuick:    maxTokensQuick,
		maxTokensHeavy:    maxTokensHeavy,
		maxTokensResearch: maxTokensResearch,
		httpClient: &http.Client{
			Timeout: 20 * time.Second,
		},
	}
}

var (
	jsonBlockRegex = regexp.MustCompile(`(?s)\{.*\}`)
	respostaRegex  = regexp.MustCompile(`(?s)"resposta"\s*:\s*"((?:[^"\\]|\\.)*)`)
)

// SanitizeHumanResponse strips JSON wrappers, escaped quotes and backslashes, ensuring clean human text.
func SanitizeHumanResponse(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}

	// If contains JSON artifacts like "resposta": "...", extract the inner message
	if strings.Contains(s, `"resposta"`) {
		if m := respostaRegex.FindStringSubmatch(s); len(m) > 1 {
			s = m[1]
		}
	}

	// Unescape JSON escape sequences to real formatting
	s = strings.ReplaceAll(s, `\n`, "\n")
	s = strings.ReplaceAll(s, `\"`, `"`)
	s = strings.ReplaceAll(s, `\\`, `\`)
	s = strings.ReplaceAll(s, `\t`, "  ")

	// If string still starts with JSON curly brace, strip lines that look like JSON keys
	if strings.HasPrefix(s, "{") || strings.HasPrefix(s, "```") {
		lines := strings.Split(s, "\n")
		var cleanLines []string
		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "```") || trimmed == "{" || trimmed == "}" ||
				strings.HasPrefix(trimmed, `"tipo":`) || strings.HasPrefix(trimmed, `"complexidade":`) ||
				strings.HasPrefix(trimmed, `"resposta":`) {
				continue
			}
			cleanLines = append(cleanLines, line)
		}
		s = strings.Join(cleanLines, "\n")
	}

	return strings.TrimSpace(s)
}

// buildCleanHistory ensures an alternating user/assistant history without duplicates or orphan backlogs.
func buildCleanHistory(history []database.ChatMessage, currentInput string) []ChatMessagePayload {
	var clean []ChatMessagePayload
	for _, h := range history {
		if strings.TrimSpace(h.Content) == "" {
			continue
		}
		// Prevent consecutive turns of the same role (deduplicate)
		if len(clean) > 0 && clean[len(clean)-1].Role == h.Role {
			clean[len(clean)-1].Content = h.Content
			continue
		}
		clean = append(clean, ChatMessagePayload{
			Role:    h.Role,
			Content: h.Content,
		})
	}

	// Direct commands may have no recorded assistant turn. Preserve their context
	// instead of discarding the request that a follow-up refers to.
	if len(clean) > 0 && clean[len(clean)-1].Role == "user" && currentInput != "" {
		if clean[len(clean)-1].Content != currentInput {
			clean[len(clean)-1].Content += "\n\nMensagem atual: " + currentInput
		}
		return clean
	}

	if currentInput != "" {
		clean = append(clean, ChatMessagePayload{
			Role:    "user",
			Content: currentInput,
		})
	}

	return clean
}

// ParseIntent sends the user's message along with sliding history, active events and long-term memory to NLU.
func (c *Client) ParseIntent(ctx context.Context, text, currentDatetime string, history []database.ChatMessage, userMemories []database.MemoriaUsuario, latestIdeia *database.Ideia, activeEvents []database.Evento, extra ...IntentContext) (*IntentResult, error) {
	if c.groqPool.IsEmpty() && c.nvidiaPool.IsEmpty() {
		return nil, ErrNoProvider
	}

	var memSb strings.Builder
	if len(userMemories) > 0 {
		memSb.WriteString("\n\nPERFIL E MEMÓRIAS PERMANENTES DO USUÁRIO (USE SEMPRE ESTE CONTEXTO PARA PERSONALIZAR):\n")
		for _, m := range userMemories {
			memSb.WriteString(fmt.Sprintf("- %s: %s\n", m.Chave, m.Valor))
		}
	}

	modules := detectIntentModules(text, history)
	conversational := len(modules) == 0
	history = trimIntentHistory(history)

	var ideiaSb strings.Builder
	if latestIdeia != nil && (modules["ideia"] || conversational) {
		modules["ideia"] = true
		ideiaSb.WriteString(fmt.Sprintf("\n\nÚLTIMA IDEIA EM DESENVOLVIMENTO (ID %d - '%s'):\nSuma atual:\n%s\nSe o usuário estiver trazendo mais argumentos, detalhes ou complementos a essa ideia, use 'tipo': 'adicionar_ideia'.\n", latestIdeia.ID, latestIdeia.Titulo, latestIdeia.SumaExecutiva))
	}

	// Context listings are the largest variable part of the prompt: send each
	// one only to requests that can act on it.
	var agendaSb strings.Builder
	if len(extra) > 0 {
		if modules["lembrete"] || modules["briefing"] {
			agendaSb.WriteString("\nROTINAS EXISTENTES (use o ID correto para alterar ou cancelar; nunca invente IDs):\n")
			for _, r := range extra[0].Routines {
				category := r.Tipo
				if value, ok := extra[0].RoutineCategories[r.ID]; ok {
					category = value
				}
				fmt.Fprintf(&agendaSb, "- ID %d: %s às %s (categoria %s, ativo %d)\n", r.ID, r.Nome, r.Horario, category, r.Ativo)
			}
		}
		if modules["checklist"] || modules["plano"] {
			agendaSb.WriteString("\nCHECKLIST DO DIA (não confundir com compromissos da agenda):\n")
			for _, task := range extra[0].Tasks {
				fmt.Fprintf(&agendaSb, "- ID %d: %s (concluída: %t)\n", task.ID, task.Description, task.Done)
			}
		}
		if modules["briefing"] {
			agendaSb.WriteString("\nCOMPOSIÇÃO ATUAL DO BRIEFING (número identifica posição do item):\n")
			for i, item := range extra[0].Briefing {
				fmt.Fprintf(&agendaSb, "- %d: %s (ação: %s; parâmetro: %s)\n", i+1, item.Titulo, item.Acao, item.Termo)
			}
		}
	}
	if len(activeEvents) > 0 && modules["agenda"] {
		agendaSb.WriteString("\n\n" + schedule.Format(activeEvents, "COMPROMISSOS ATIVOS — grupos e IDs reais", time.UTC))
		agendaSb.WriteString("\nPara alterar uma linha existente use acao alterar_evento com seu ID. Cada dia/horário tem ID próprio. Não transforme atualização em cadastro nem delete e recrie a atividade.\n")
	}

	var prompt strings.Builder
	prompt.WriteString(intentCore)
	fmt.Fprintf(&prompt, "\nHorário atual de referência: %s.%s%s%s\n", currentDatetime, memSb.String(), ideiaSb.String(), agendaSb.String())
	for _, module := range intentModules {
		if modules[module.name] {
			prompt.WriteString("\n" + module.text)
		}
	}
	// The full runtime catalog (states and requirements) answers capability
	// questions and keeps free conversation from denying integrations.
	if modules["sistema"] || conversational {
		prompt.WriteString(c.capabilityPrompt())
	}
	systemPrompt := prompt.String()

	messages := []ChatMessagePayload{
		{Role: "system", Content: systemPrompt},
	}
	messages = append(messages, buildCleanHistory(history, text)...)

	reqPayload := ChatCompletionRequest{
		Model:       c.groqModel,
		Messages:    messages,
		Temperature: 0.3,
		MaxTokens:   c.maxTokensQuick,
		Structured:  true,
	}

	apiRes, err := c.doRequest(ctx, reqPayload)
	if err != nil {
		return nil, err
	}

	rawResp := apiRes.Text
	match := jsonBlockRegex.FindString(rawResp)
	if match == "" {
		if strings.Contains(rawResp, "{") {
			return nil, fmt.Errorf("resposta de intenção incompleta")
		}
		return &IntentResult{
			Tipo:             "conversa",
			Resposta:         SanitizeHumanResponse(rawResp),
			PromptTokens:     apiRes.PromptTokens,
			CompletionTokens: apiRes.ComplTokens,
			TotalTokens:      apiRes.TotalTokens,
			ProvedorUsado:    apiRes.Provider,
			ModeloUsado:      apiRes.Model,
		}, nil
	}

	var res IntentResult
	if err := json.Unmarshal([]byte(match), &res); err != nil {
		return nil, fmt.Errorf("resposta de intenção inválida: %w", err)
	}

	res.Resposta = SanitizeHumanResponse(res.Resposta)
	res.PromptTokens = apiRes.PromptTokens
	res.CompletionTokens = apiRes.ComplTokens
	res.TotalTokens = apiRes.TotalTokens
	res.ProvedorUsado = apiRes.Provider
	res.ModeloUsado = apiRes.Model
	return &res, nil
}

// GenerateBriefing generates a proactive morning briefing based on today's events and goals.
func (c *Client) GenerateBriefing(ctx context.Context, todayStr string, events []database.Evento, goals []database.Objetivo) (string, error) {
	prompt := fmt.Sprintf(`Você é o ATLAS, assistente executivo estilo JARVIS. Apresente um briefing matinal refinado, claro e direto para o dia %s.
Compromissos agendados: %d
Metas ativas: %d

Diretrizes:
- Tom sereno, polido, focado e profissional.
- Destaque os compromissos principais e horários de saída com calma.
- Deixe 1 reflexão estratégica para guiar a atenção do dia.
- Máximo 2 parágrafos.`, todayStr, len(events), len(goals))

	reqPayload := ChatCompletionRequest{
		Model: c.groqModel,
		Messages: []ChatMessagePayload{
			{Role: "system", Content: "Você é o ATLAS: assistente executivo refinado e inteligente estilo JARVIS."},
			{Role: "user", Content: prompt},
		},
		Temperature: 0.3,
		MaxTokens:   350,
	}

	res, err := c.doRequest(ctx, reqPayload)
	if err != nil {
		return "", err
	}
	return res.Text, nil
}

// GenerateReview generates a calm, insightful evening review.
func (c *Client) GenerateReview(ctx context.Context, todayStr string, events []database.Evento, goals []database.Objetivo) (string, error) {
	prompt := fmt.Sprintf(`Você é o ATLAS, assistente executivo estilo JARVIS. É o fechamento do dia %s.
Gere um balanço do dia:
- Tom elegante, respeitoso, sóbrio e reflexivo.
- Faça um breve resumo do dia e sugira uma reflexão madura para descanso e planejamento de amanhã.
- Máximo 2 parágrafos. Sem broncas ou agressividade.`, todayStr)

	reqPayload := ChatCompletionRequest{
		Model: c.groqModel,
		Messages: []ChatMessagePayload{
			{Role: "system", Content: "Você é o ATLAS: assistente executivo refinado e inteligente estilo JARVIS."},
			{Role: "user", Content: prompt},
		},
		Temperature: 0.3,
		MaxTokens:   350,
	}

	res, err := c.doRequest(ctx, reqPayload)
	if err != nil {
		return "", err
	}
	return res.Text, nil
}

// AnalyzeWithModel executes inference with a targeted model, enabling multi-model Swarm distribution.
func (c *Client) AnalyzeWithModel(ctx context.Context, model, text string, maxTokens int) (*APIResponse, error) {
	if maxTokens <= 0 {
		maxTokens = 320
	}
	payload := ChatCompletionRequest{
		Model: model,
		Messages: []ChatMessagePayload{
			{Role: "system", Content: c.capabilityPrompt()},
			{Role: "user", Content: text},
		},
		Temperature: 0.3,
		MaxTokens:   maxTokens,
	}

	// 1. Tenta Groq com o modelo específico solicitado
	if !c.groqPool.IsEmpty() {
		res, err := c.executePoolAPI(ctx, "https://api.groq.com/openai/v1/chat/completions", c.groqPool, payload)
		if err == nil && res != nil {
			return res, nil
		}
	}

	// 2. Fallback para DeepAnalyze
	return c.DeepAnalyze(ctx, text, nil)
}

// DeepAnalyze delegates heavy research, complex analysis or strategic evaluations.
// Prioriza Groq com OpenAI GPT-OSS 120B (sub-segundo) e faz fallback para Qwen 27B e NVIDIA NIM.
func (c *Client) DeepAnalyze(ctx context.Context, text string, history []database.ChatMessage) (*APIResponse, error) {
	systemPrompt := `Você é o ATLAS: assistente executivo e estrategista de alto nível estilo JARVIS.
Você foi acionado para uma análise aprofundada, pesquisa ou raciocínio complexo.
Responda com extrema sofisticação, profundidade analítica, clareza cirúrgica e elegância, apontando dados, riscos, custos de oportunidade e passos recomendados.`
	systemPrompt += c.capabilityPrompt()

	messages := []ChatMessagePayload{
		{Role: "system", Content: systemPrompt},
	}
	messages = append(messages, buildCleanHistory(history, text)...)

	payload := ChatCompletionRequest{
		Model:       "openai/gpt-oss-120b",
		Messages:    messages,
		Temperature: 0.3,
		MaxTokens:   c.maxTokensHeavy,
	}

	// 1. Tenta Groq primeiro (velocidade relâmpago de ~0.8s) com GPT-OSS 120B
	if !c.groqPool.IsEmpty() {
		res, err := c.executePoolAPI(ctx, "https://api.groq.com/openai/v1/chat/completions", c.groqPool, payload)
		if err == nil && res != nil {
			return res, nil
		}
		// Fallback no Groq para Qwen 27B
		payload.Model = c.groqModel
		res, err = c.executePoolAPI(ctx, "https://api.groq.com/openai/v1/chat/completions", c.groqPool, payload)
		if err == nil && res != nil {
			return res, nil
		}
	}

	// 2. Fallback para NVIDIA NIM caso Groq atinja rate limit ou oscile
	if !c.nvidiaPool.IsEmpty() {
		payload.Model = c.nvidiaModel
		return c.executePoolAPI(ctx, "https://integrate.api.nvidia.com/v1/chat/completions", c.nvidiaPool, payload)
	}

	return nil, fmt.Errorf("nenhum provedor de IA disponível para análise profunda")
}

// ResearchAnalyze executes unconstrained deep research with expanded output tokens.
func (c *Client) ResearchAnalyze(ctx context.Context, text string, history []database.ChatMessage) (*APIResponse, error) {
	systemPrompt := `Você é o ATLAS no MODO PESQUISA & SÍNTESE APROFUNDADA (JARVIS Research Core).
Você tem autorização para produzir respostas completas, extensas, densas e minuciosas, sem cortes ou truncamentos prematuros.
Diretrizes do Perfil de Pesquisa:
1. Traga conceitos fundamentais, contexto histórico/técnico e o estado da arte.
2. Apresente múltiplos pontos de vista, referências, artigos e escolas de pensamento relevantes.
3. Estruture em tópicos claros, com introdução, desenvolvimento analítico, exemplos práticos e conclusões executivas.
4. Jamais economize explicações essenciais: priorize riqueza conceitual, precisão e clareza analítica.`
	systemPrompt += c.capabilityPrompt()

	messages := []ChatMessagePayload{
		{Role: "system", Content: systemPrompt},
	}
	messages = append(messages, buildCleanHistory(history, text)...)

	payload := ChatCompletionRequest{
		Model:       "openai/gpt-oss-120b",
		Messages:    messages,
		Temperature: 0.3,
		MaxTokens:   c.maxTokensResearch,
	}

	// 1. Tenta Groq primeiro (sub-segundo)
	if !c.groqPool.IsEmpty() {
		res, err := c.executePoolAPI(ctx, "https://api.groq.com/openai/v1/chat/completions", c.groqPool, payload)
		if err == nil && res != nil {
			return res, nil
		}
		payload.Model = c.groqModel
		res, err = c.executePoolAPI(ctx, "https://api.groq.com/openai/v1/chat/completions", c.groqPool, payload)
		if err == nil && res != nil {
			return res, nil
		}
	}

	// 2. Fallback para NVIDIA NIM
	if !c.nvidiaPool.IsEmpty() {
		payload.Model = c.nvidiaModel
		return c.executePoolAPI(ctx, "https://integrate.api.nvidia.com/v1/chat/completions", c.nvidiaPool, payload)
	}

	return nil, fmt.Errorf("nenhum provedor de IA disponível para pesquisa profunda")
}

func (c *Client) doRequest(ctx context.Context, payload ChatCompletionRequest) (*APIResponse, error) {
	var failures []error
	// 1. Tenta Groq primeiro (velocidade relâmpago de ~0.3s) com pool de chaves
	if !c.groqPool.IsEmpty() {
		groqPayload := payload
		groqPayload.Model = c.groqModel
		res, err := c.executePoolAPI(ctx, "https://api.groq.com/openai/v1/chat/completions", c.groqPool, groqPayload)
		if err == nil && res != nil {
			return res, nil
		}
		failures = append(failures, err)
		// Quotas/model access are model-scoped. Use one production alternative
		// before the independently configured NVIDIA provider, without loops.
		if ctx.Err() == nil && modelFallbackAllowed(err) && c.groqModel != "openai/gpt-oss-20b" {
			groqPayload.Model = "openai/gpt-oss-20b"
			res, fallbackErr := c.executePoolAPI(ctx, "https://api.groq.com/openai/v1/chat/completions", c.groqPool, groqPayload)
			if fallbackErr == nil && res != nil {
				return res, nil
			}
			failures = append(failures, fallbackErr)
		}
	}

	// 2. Fallback para NVIDIA NIM com pool de chaves caso Groq oscile
	if !c.nvidiaPool.IsEmpty() {
		nvidiaPayload := payload
		nvidiaPayload.Model = c.nvidiaModel
		res, err := c.executePoolAPI(ctx, "https://integrate.api.nvidia.com/v1/chat/completions", c.nvidiaPool, nvidiaPayload)
		if err == nil && res != nil {
			return res, nil
		}
		failures = append(failures, err)
	}

	if len(failures) == 0 {
		return nil, ErrNoProvider
	}
	return nil, errors.Join(failures...)
}

func (c *Client) executePoolAPI(ctx context.Context, url string, keyPool *pool.KeyPool, payload ChatCompletionRequest) (*APIResponse, error) {
	if keyPool.IsEmpty() {
		return nil, fmt.Errorf("nenhuma chave disponível para %s", url)
	}

	keys := keyPool.OrderedKeys()
	var lastErr error

	for _, key := range keys {
		res, err := c.executeAPI(ctx, url, key, payload)
		if err == nil && res != nil {
			return res, nil
		}
		lastErr = err
	}

	return nil, lastErr
}

// nvidiaTimeout bounds the fallback provider. Its larger hosted models need
// several seconds for a full intent prompt; 4s made every fallback expire.
const nvidiaTimeout = 15 * time.Second

func (c *Client) executeAPI(ctx context.Context, url, apiKey string, payload ChatCompletionRequest) (*APIResponse, error) {
	provider := "NVIDIA"
	if strings.Contains(url, "groq") {
		provider = "Groq"
	}
	// Preserve the provider quota budget for prose. Structured extraction uses
	// its own configured budget so longer action JSON is not silently truncated.
	if strings.Contains(url, "groq") && !payload.Structured && payload.MaxTokens > 350 {
		payload.MaxTokens = 350
	}
	if payload.MaxTokens <= 0 {
		payload.MaxTokens = 300
	}
	if provider == "Groq" {
		if payload.Structured {
			payload.ResponseFormat = &ResponseFormat{Type: "json_object"}
		}
		if strings.HasPrefix(payload.Model, "qwen/") {
			payload.ReasoningEffort = "none"
			payload.ReasoningFormat = "hidden"
		}
		if strings.HasPrefix(payload.Model, "openai/gpt-oss-") {
			payload.ReasoningEffort = "low"
			hidden := false
			payload.IncludeReasoning = &hidden
		}
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	callCtx := ctx
	if strings.Contains(url, "nvidia") {
		var nvidiaCancel context.CancelFunc
		callCtx, nvidiaCancel = context.WithTimeout(ctx, nvidiaTimeout)
		defer nvidiaCancel()
	}

	req, err := http.NewRequestWithContext(callCtx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create req: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/122.0.0.0 Safari/537.36")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, &TransportError{Provider: provider, Cause: err}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		var detail struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		_ = json.Unmarshal(respBody, &detail)
		code := detail.Error.Code
		if !providerCode.MatchString(code) {
			code = "provider_error"
		}
		return nil, &ProviderError{Provider: provider, Model: payload.Model, Status: resp.StatusCode, Code: code}
	}

	var res ChatCompletionResponse
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	if len(res.Choices) == 0 {
		return nil, fmt.Errorf("api returned 0 choices")
	}
	if res.Choices[0].FinishReason == "length" {
		return nil, ErrTruncated
	}

	provider = "groq"
	if strings.Contains(url, "nvidia") {
		provider = "nvidia"
	}

	content := strings.TrimSpace(res.Choices[0].Message.Content)
	if content == "" {
		return nil, ErrNoFinalAnswer
	}

	return &APIResponse{
		Text:         content,
		Provider:     provider,
		Model:        payload.Model,
		PromptTokens: res.Usage.PromptTokens,
		ComplTokens:  res.Usage.CompletionTokens,
		TotalTokens:  res.Usage.TotalTokens,
	}, nil
}
