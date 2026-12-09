package server

// Deterministic routing of common phrases to commands (zero tokens).
import (
	"strings"

	"atlas/pkg/catholic"
	"atlas/pkg/email"
	"atlas/pkg/synonyms"
)

func matchFastPath(text string) (string, bool) {
	if cmd, ok := expenseFastPath(text); ok {
		return cmd, true
	}
	if cmd, ok := spokenCommand(text); ok {
		return cmd, true
	}
	// "converte pra epub", "gera o ebook", "manda pro kindle" (not "o que é epub?").
	if wantsEPUB(text) && !strings.Contains(text, "?") && len(strings.Fields(text)) <= 8 {
		return "/epub", true
	}
	norm := strings.ToLower(strings.TrimSpace(text))
	clean := strings.Trim(synonyms.RemoveAccents(norm), ".,!?\"'#;:")
	// Mutations and recurrence must retain their parameters for automation/NLU.
	tokensForOperation := synonyms.TokenizeAndCanonicalize(clean)
	// Only a whole-category request can open a bulk deletion confirmation.
	bulkCleanup := false
	if len(tokensForOperation) >= 2 && tokensForOperation[0] == "apagar" {
		bulkCleanup = true
		for _, t := range tokensForOperation[1:] {
			switch t {
			case "o", "os", "a", "as", "todo", "agenda", "automacao", "lembrete":
			default:
				bulkCleanup = false
			}
		}
	}
	deleteBill := synonyms.MatchCanonical(tokensForOperation, "apagar") && synonyms.MatchCanonical(tokensForOperation, "conta")

	// 1. Terminal Sonar / Bash Shortcuts
	if strings.HasPrefix(clean, "sonar ") {
		return "/sonar " + strings.TrimSpace(text[len("sonar "):]), true
	}
	if strings.HasPrefix(clean, "$") {
		return "/sonar " + strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), "$")), true
	}
	if clean == "git status" || clean == "git diff" || clean == "git branch" || clean == "git log" ||
		clean == "pwd" || clean == "ls" || clean == "ls -la" || clean == "df -h" || clean == "free -m" || clean == "uptime" {
		return "/sonar " + clean, true
	}

	// 1.1 Ferramentas Executivas Globais (Python Sandbox, Web Crawler & Swarm)
	if strings.HasPrefix(strings.TrimSpace(text), "```python\n") || strings.HasPrefix(strings.TrimSpace(text), "```py\n") {
		// Bloco de código python formatado
		code := text
		if idx := strings.Index(code, "```python"); idx != -1 {
			code = code[idx+len("```python"):]
		} else if idx := strings.Index(code, "```py"); idx != -1 {
			code = code[idx+len("```py"):]
		}
		if endIdx := strings.LastIndex(code, "```"); endIdx != -1 {
			code = code[:endIdx]
		}
		if strings.TrimSpace(code) != "" {
			return "/py " + strings.TrimSpace(code), true
		}
	}
	if strings.HasPrefix(clean, "py ") || strings.HasPrefix(clean, "py:") {
		return "/py " + strings.TrimSpace(text[len("py "):]), true
	}
	if strings.HasPrefix(clean, "python ") || strings.HasPrefix(clean, "python:") {
		return "/py " + strings.TrimSpace(text[len("python "):]), true
	}
	for _, p := range []string{"executar python ", "rodar python ", "executa python ", "roda python ", "executar script ", "rodar script ", "executa script ", "roda script "} {
		if strings.HasPrefix(clean, p) {
			return "/py " + strings.TrimSpace(text[len(p):]), true
		}
	}
	if strings.HasPrefix(clean, "crawl ") {
		return "/crawl " + strings.TrimSpace(text[len("crawl "):]), true
	}
	if strings.HasPrefix(clean, "crawler ") {
		return "/crawl " + strings.TrimSpace(text[len("crawler "):]), true
	}
	if strings.HasPrefix(clean, "rastrear ") {
		return "/crawl " + strings.TrimSpace(text[len("rastrear "):]), true
	}
	if strings.HasPrefix(clean, "swarm ") {
		return "/swarm " + strings.TrimSpace(text[len("swarm "):]), true
	}
	if strings.HasPrefix(clean, "deliberar ") {
		return "/swarm " + strings.TrimSpace(text[len("deliberar "):]), true
	}
	if strings.HasPrefix(clean, "conselho ") {
		return "/swarm " + strings.TrimSpace(text[len("conselho "):]), true
	}
	if command, ok := capabilityFastPath(text); ok {
		return command, true
	}
	if unsupportedEmailOperation(text) {
		return "/capacidades emails", true
	}
	if command, ok := planningFastPath(text); ok {
		return command, true
	}
	if command, ok := helpFastPath(text); ok {
		return command, true
	}
	if command, ok := pdfFastPath(text); ok {
		return command, true
	}
	if command, ok := checklistFastPath(text); ok {
		return command, true
	}
	if synonyms.MatchCanonical(tokensForOperation, "salario") || synonyms.MatchCanonical(tokensForOperation, "simular") || strings.Contains(clean, "posso comprar") || strings.Contains(clean, "posso adquirir") {
		return "", false
	}
	if !automationOperation(clean) {
		if synonyms.MatchCanonical(tokensForOperation, "visao_dia") && (len(tokensForOperation) <= 4 || synonyms.MatchCanonical(tokensForOperation, "ver")) {
			return "/dia", true
		}
		if synonyms.MatchCanonical(tokensForOperation, "automacao") && (len(tokensForOperation) <= 4 || synonyms.MatchCanonical(tokensForOperation, "ver")) {
			return "/automacoes", true
		}
		if synonyms.MatchCanonical(tokensForOperation, "lembrete") && (len(tokensForOperation) <= 4 || synonyms.MatchCanonical(tokensForOperation, "ver")) {
			return "/lembretes", true
		}
	}
	if automationOperation(clean) && (!bulkCleanup && !deleteBill || synonyms.MatchCanonical(tokensForOperation, "nao")) {
		return "", false
	}
	if isBriefingConfiguration(clean) {
		return "", false
	}
	if requiresSequence(clean) {
		return "", false
	}
	if clean == "briefing" || clean == "meu briefing" || clean == "briefing matinal" {
		return "/briefing", true
	}
	if clean == "review" || clean == "fechamento" || clean == "fechamento do dia" || clean == "auditoria do dia" {
		return "/review", true
	}

	// E-mail (somente leitura e curadoria de mensagens)
	emailTerm := synonyms.MatchCanonical(tokensForOperation, "email") || strings.Contains(clean, "email") || strings.Contains(clean, "e-mail") || strings.Contains(clean, "e mail") ||
		strings.Contains(clean, "inbox") || strings.Contains(clean, "caixa de entrada") || strings.Contains(clean, "correio")
	if emailTerm {
		isConfigIntent := strings.Contains(clean, "meu email e ") || strings.Contains(clean, "meu email:") ||
			strings.Contains(clean, "mudar email") || strings.Contains(clean, "alterar email") || strings.Contains(clean, "trocar email")
		if !isConfigIntent {
			if email.HasQueryFilters(clean) || email.WantsSummary(clean) || strings.Contains(clean, "recentes") || strings.Contains(clean, "ultimos") {
				return "/emails " + text, true
			}
			return "/emails", true
		}
	}

	tokens := synonyms.TokenizeAndCanonicalize(clean)

	// 2. Limpeza com Confirmação (Prioridade para segurança)
	// Aceita sinônimos de exclusão: apagar, deletar, limpar, remover, excluir, zerar, eliminar, resetar...
	if synonyms.MatchCanonical(tokens, "apagar") {
		// Se for apagar tudo / deletar tudo / limpar tudo (sem especificar apenas agenda ou lembrete)
		if clean == "apagar tudo" || clean == "deletar tudo" || clean == "limpar tudo" || clean == "zerar tudo" || clean == "excluir tudo" ||
			(synonyms.MatchCanonical(tokens, "todo") && len(tokens) <= 2) {
			return "/limpar_tudo", true
		}
		if synonyms.MatchCanonical(tokens, "lembrete") {
			if strings.Contains(clean, "limpar") || strings.Contains(clean, "zerar") || synonyms.MatchCanonical(tokens, "todo") || len(tokens) <= 3 {
				return "/limpar_lembretes", true
			}
		}
		if synonyms.MatchCanonical(tokens, "automacao") && synonyms.MatchCanonical(tokens, "todo") {
			return "/limpar_automacoes", true
		}
		if synonyms.MatchCanonical(tokens, "agenda") {
			if strings.Contains(clean, "limpar") || strings.Contains(clean, "zerar") || synonyms.MatchCanonical(tokens, "todo") || len(tokens) <= 3 {
				return "/limpar_agenda", true
			}
		}
	}

	// Mercado: dólar, bitcoin e Ibovespa
	if (synonyms.MatchCanonical(tokens, "cotacao") || strings.Contains(clean, "bolsa de valores")) && len(tokens) <= 6 {
		return "/mercado", true
	}

	// Palavra do dia (vocabulário)
	if synonyms.MatchCanonical(tokens, "palavra_do_dia") || strings.Contains(clean, "palavra do dia") || strings.Contains(clean, "palavra de hoje") || strings.Contains(clean, "palavra diaria") {
		return "/palavra", true
	}

	// 3. Santo do Dia, Bíblia Católica & Vulgata, Liturgia
	if synonyms.MatchCanonical(tokens, "santo") || strings.Contains(clean, "santo do dia") || strings.Contains(clean, "santo de hoje") ||
		strings.Contains(clean, "qual o santo") || strings.Contains(clean, "quem e o santo") || strings.Contains(clean, "padroeiro de hoje") {
		return "/santo", true
	}

	if synonyms.MatchCanonical(tokens, "versiculo") || strings.Contains(clean, "versiculo") || strings.Contains(clean, "vulgata") ||
		strings.Contains(clean, "passagem biblica") || strings.HasPrefix(clean, "biblia") {
		trimmedRef := clean
		for _, prefix := range []string{"versiculo do dia", "versiculo de hoje", "versiculo aleatorio", "me de um versiculo", "leia o versiculo", "versiculo", "biblia", "passagem biblica", "vulgata de", "vulgata"} {
			trimmedRef = strings.TrimSpace(strings.TrimPrefix(trimmedRef, prefix))
		}
		if trimmedRef != "" {
			return "/versiculo " + trimmedRef, true
		}
		return "/versiculo", true
	}

	// Referência bíblica direta (ex: "João 3:16", "Sl 23:1", "Mt 6:9-13", "Sabedoria 3:1")
	if clean != "hoje" && clean != "dia" && clean != "aleatorio" {
		if _, _, _, _, err := catholic.ParseReference(clean); err == nil && len(tokens) <= 5 && !strings.Contains(clean, "marcar") && !strings.Contains(clean, "agendar") {
			return "/versiculo " + clean, true
		}
	}

	// Liturgia das Horas
	if strings.Contains(clean, "liturgia das horas") || strings.Contains(clean, "liturgiadashoras") ||
		strings.Contains(clean, "laudes") || strings.Contains(clean, "vesperas") || strings.Contains(clean, "completas") ||
		strings.Contains(clean, "oficio das leituras") {
		if strings.Contains(clean, "desativar") || strings.Contains(clean, "desligar") || strings.Contains(clean, "off") || strings.Contains(clean, "cancelar") {
			return "/horas desativar", true
		}
		if strings.Contains(clean, "ativar") || strings.Contains(clean, "ligar") || strings.Contains(clean, "on") {
			return "/horas ativar", true
		}
		if strings.Contains(clean, "status") {
			return "/horas status", true
		}
		if strings.Contains(clean, "laudes") {
			return "/horas laudes", true
		}
		if strings.Contains(clean, "vesperas") {
			return "/horas vesperas", true
		}
		if strings.Contains(clean, "completas") {
			return "/horas completas", true
		}
		if strings.Contains(clean, "oficio") {
			return "/horas oficio", true
		}
		return "/horas", true
	}

	if strings.Contains(clean, "liturgia") || strings.Contains(clean, "evangelho") {
		return "/liturgia", true
	}

	// 3.1 Contas, Cartões, Faturas e Assinaturas (Alerta contínuo 3 dias antes)
	if (synonyms.MatchCanonical(tokens, "conta") || strings.Contains(clean, "fatura") || strings.Contains(clean, "assinatura")) &&
		(strings.Contains(clean, "apagar") || strings.Contains(clean, "deletar") || strings.Contains(clean, "remover")) {
		term := clean
		for _, prefix := range []string{"apagar conta", "deletar conta", "remover conta", "apagar", "deletar", "remover"} {
			term = strings.TrimSpace(strings.TrimPrefix(term, prefix))
		}
		if term != "" {
			return "/apagar_conta " + term, true
		}
	}

	if clean == "contas a pagar" || clean == "contas para pagar" || clean == "contas" || clean == "minhas contas" ||
		clean == "ver contas" || clean == "listar contas" || clean == "quais contas vencem" || clean == "faturas" || clean == "assinaturas" ||
		((synonyms.MatchCanonical(tokens, "conta") || strings.Contains(clean, "fatura") || strings.Contains(clean, "assinatura")) && synonyms.MatchCanonical(tokens, "ver")) {
		if !strings.Contains(clean, "anotar") && !strings.Contains(clean, "cadastrar") && !strings.Contains(clean, "nova") && !strings.Contains(clean, "adicionar") && !strings.Contains(clean, "dia") {
			return "/contas", true
		}
	}

	if synonyms.MatchCanonical(tokens, "pagar") {
		term := clean
		for _, prefix := range []string{"paguei o", "paguei a", "paguei", "pagar o", "pagar a", "pagar", "marcar como pago", "marcar como paga", "quitei o", "quitei a", "quitei", "baixar conta", "baixar a conta", "baixar"} {
			term = strings.TrimSpace(strings.TrimPrefix(term, prefix))
		}
		for _, sfx := range []string{" pago", " paga", " quitado", " quitada"} {
			term = strings.TrimSpace(strings.TrimSuffix(term, sfx))
		}
		if term != "" && !strings.Contains(term, "quanto") && !strings.Contains(term, "quando") && !strings.Contains(term, "como") && term != "contas a pagar" {
			return "/pagar " + term, true
		}
	}

	// 4. CALENDÁRIO / MÊS COMPLETO (Separado categoricamente de "hoje")
	// Captura: "calendario", "me mostre o calendario", "ver calendario", "calendario do mes", "ver mes", "grade", "mensal", etc.
	if synonyms.MatchCanonical(tokens, "calendario") || strings.Contains(clean, "do mes") || strings.Contains(clean, "deste mes") {
		if !strings.Contains(clean, "marcar") && !strings.Contains(clean, "agendar") && !strings.Contains(clean, "adicionar") {
			return "/mes", true
		}
	}

	// 5. HOJE (Apenas a agenda do dia atual com tempos de preparo e saída)
	switch clean {
	case "hoje", "o que tenho hoje", "o que eu tenho hoje", "o que tenho pra hoje", "agenda de hoje", "minha agenda de hoje", "compromissos de hoje", "meus compromissos de hoje", "ver agenda de hoje", "mostre minha agenda de hoje":
		return "/hoje", true
	}
	// Consulta direta de agenda / compromissos sem especificar outra coisa: "agenda", "minha agenda", "compromissos", "ver agenda", "listar tarefas"
	if synonyms.MatchCanonical(tokens, "agenda") && (len(tokens) <= 3 || synonyms.MatchCanonical(tokens, "ver") || synonyms.MatchCanonical(tokens, "todo")) {
		if !strings.Contains(clean, "marcar") && !strings.Contains(clean, "agendar") && !strings.Contains(clean, "adicionar") && !strings.Contains(clean, "nova") {
			return "/agenda", true
		}
	}

	// 6. Perfil / Memória Permanente
	if strings.Contains(clean, "perfil") || strings.Contains(clean, "minha memoria") || strings.Contains(clean, "minhas memorias") ||
		strings.Contains(clean, "o que sabe sobre mim") || strings.Contains(clean, "o que voce sabe") || clean == "quem sou eu" {
		return "/perfil", true
	}

	// 7. Metas / Objetivos
	// Captura: "metas", "minhas metas", "ver metas", "listar objetivos", "consultar alvos"
	if synonyms.MatchCanonical(tokens, "meta") && (clean == "metas" || clean == "objetivos" || synonyms.MatchCanonical(tokens, "ver") || len(tokens) <= 3) {
		if !strings.Contains(clean, "criar") && !strings.Contains(clean, "nova") && !strings.Contains(clean, "definir") {
			return "/metas", true
		}
	}

	// 8. Ideias / Projetos (quando NÃO for anotação de nova ideia)
	// Captura: "ideias", "minhas ideias", "ver projetos", "listar ideias"
	if synonyms.MatchCanonical(tokens, "ideia") && (clean == "ideias" || clean == "projetos" || synonyms.MatchCanonical(tokens, "ver") || len(tokens) <= 3) {
		if !strings.Contains(clean, "anotar") && !strings.Contains(clean, "nova") && !strings.Contains(clean, "tive") {
			return "/ideias", true
		}
	}

	// 9. Lembretes / Rotinas (quando NÃO for criação)
	// Captura: "lembretes", "minhas rotinas", "ver rotinas", "listar avisos", "mostrar alarmes"
	if synonyms.MatchCanonical(tokens, "lembrete") && (clean == "lembretes" || clean == "rotinas" || synonyms.MatchCanonical(tokens, "ver") || len(tokens) <= 3) {
		if !strings.Contains(clean, "criar") && !strings.Contains(clean, "novo") && !strings.Contains(clean, "lembrar") {
			return "/lembretes", true
		}
	}

	// 10. Tokens / Telemetria
	if strings.Contains(clean, "token") || strings.Contains(clean, "consumo") || strings.Contains(clean, "gasto de tokens") {
		return "/tokens", true
	}

	// 11. HUD / Painel
	if clean == "hud" || clean == "painel" || strings.Contains(clean, "abrir hud") || strings.Contains(clean, "abrir painel") {
		return "/hud", true
	}

	// 12. Ajuda / Menu
	if clean == "ajuda" || clean == "help" || clean == "menu" || clean == "como usar" || clean == "comandos" {
		return "/ajuda", true
	}

	// 13. Backup
	if clean == "backup" || strings.Contains(clean, "fazer backup") {
		return "/backup", true
	}

	return "", false
}
