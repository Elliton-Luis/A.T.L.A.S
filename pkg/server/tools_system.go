package server

// System tools: local terminal bridge, Python, crawler, expert council,
// token usage and backup.
import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"atlas/pkg/crawler"
	"atlas/pkg/tools"
)

func (s *Server) systemTools() []tools.Tool {
	return []tools.Tool{
		{
			Name: "executar_terminal", Commands: []string{"/sonar", "$"}, Failure: "⚠️ Falha na bridge Sonar: %v",
			Usage: "🛰️ *ATLAS ⇄ SONAR Bridge (Terminal Linux)*\n\nExecute comandos bash diretamente na sua máquina local com zero tokens:\n\n• `/sonar git status`\n• `/sonar git diff`\n• `/sonar ls -la`\n• `/sonar df -h`\n• `$ <comando bash>`\n\n_Atalho rápido: use `$ comando` para executar direto!_",
			Run:   s.runTerminal,
		},
		{
			Name: "executar_codigo", Aliases: []string{"executar_python", "python"}, Commands: []string{"/py", "/python"}, Typing: true,
			Failure: "⚠️ Falha ao executar script Python: %v",
			Usage:   "🐍 *ATLAS — Interpretador Python*\n\nExecute código Python diretamente no ambiente local.\n\nUso:\n`/py print('Olá mundo')`\nou envie blocos de código com `/py`.",
			Run:     s.runPython,
		},
		{
			Name: "rastrear_site", Commands: []string{"/crawl", "/rastrear"}, Failure: "⚠️ Falha no rastreamento: %v",
			Usage:  "🕷️ *ATLAS — Web Crawler*\n\nRastreia múltiplas páginas internas de um site e consolida o conteúdo.\n\nUso: `/crawl https://exemplo.com`",
			Notice: "🕷️ *Iniciando Rastreamento Web...*\nExplorando páginas internas de `%s` (limite: 5 páginas)...",
			Run:    s.crawlSite,
		},
		{
			Name: "deliberar", Commands: []string{"/swarm", "/deliberar", "/conselho"}, Failure: "⚠️ Falha na deliberação dos especialistas: %v",
			Usage:  "🏛️ *ATLAS — Conselho de Especialistas (Multi-Agentes Swarm)*\n\nDespacha três agentes simultâneos (Pesquisador, Analista e Crítico Socrático) para uma deliberação aprofundada.\n\nUso: `/swarm Devo lançar o produto agora?`",
			Notice: "🏛️ *Conselho de Inteligência Convocado!*\n\nAcionando *Pesquisador*, *Analista* e *Crítico Socrático* em paralelo sobre:\n👉 _%s_...",
			Run:    s.deliberate,
		},
		{
			Name: "abrir_painel",
			Run: func(context.Context, tools.Input) (string, error) {
				return "*Painel ATLAS*\n" + s.getPublicURL() + "/hud?token=" + s.cfg.CalendarToken, nil
			},
		},
		{
			Name: "ver_tokens", Commands: []string{"/tokens"}, Failure: "⚠️ Não foi possível consultar consumo.",
			Run: s.tokenUsage,
		},
		{
			Name: "fazer_backup", Commands: []string{"/backup"}, Failure: "%v",
			Run: s.sendBackup,
		},
	}
}

func (s *Server) runTerminal(ctx context.Context, in tools.Input) (string, error) {
	command := strings.TrimSpace(in.Term)
	if command == "" {
		return "Qual comando explícito deseja executar na bridge Sonar?", nil
	}
	result, err := s.sonarClient.Execute(ctx, command, "")
	if err != nil {
		return "", err
	}
	if !result.OK || result.ExitCode != 0 {
		return fmt.Sprintf("⚠️ Comando terminou com código %d.\n%s\n%s", result.ExitCode, result.Output, result.Error), nil
	}
	if strings.TrimSpace(result.Output) == "" {
		return "✅ Comando executado sem saída de texto.", nil
	}
	return "*Saída da bridge Sonar*\n```text\n" + result.Output + "\n```", nil
}

func (s *Server) runPython(ctx context.Context, in tools.Input) (string, error) {
	code := strings.TrimSpace(in.Term)
	if code == "" {
		return "⚠️ Por favor, forneça o código Python a ser executado.", nil
	}
	for _, fence := range []string{"```python", "```py", "```"} {
		code = strings.TrimPrefix(code, fence)
	}
	code = strings.TrimSpace(strings.TrimSuffix(code, "```"))
	result, err := s.interpreter.RunPython(ctx, code)
	if err != nil {
		return "", err
	}
	return result.FormatTelegramHUD(), nil
}

func (s *Server) crawlSite(ctx context.Context, in tools.Input) (string, error) {
	link := strings.TrimSpace(in.URL)
	if link == "" {
		link = strings.TrimSpace(in.Term)
	}
	if link == "" {
		return "Qual site deseja rastrear?", nil
	}
	if !strings.HasPrefix(link, "https://") && !strings.HasPrefix(link, "http://") {
		link = "https://" + link
	}
	result, err := s.crawler.Crawl(ctx, link, crawler.DefaultOptions())
	if err != nil {
		return "", err
	}
	if len(result.Pages) == 0 {
		return "", errors.New("nenhuma página retornou conteúdo")
	}
	var out strings.Builder
	fmt.Fprintf(&out, "🕷️ *Rastreamento Concluído!* (`%s`)\n📄 *Páginas varridas:* %d\n⏱️ *Tempo:* %dms\n\n", result.Host, len(result.Pages), result.Duration.Milliseconds())
	for i, page := range result.Pages {
		fmt.Fprintf(&out, "• *%d. %s*\n  `%s`\n", i+1, page.Title, page.URL)
	}
	out.WriteString("\n_Envie `/pesquisa <termo>` ou faça perguntas sobre o conteúdo dessas páginas._")
	return out.String(), nil
}

func (s *Server) deliberate(ctx context.Context, in tools.Input) (string, error) {
	topic := strings.TrimSpace(in.Term)
	if topic == "" {
		return "Sobre qual tema deseja reunir o conselho?", nil
	}
	result, err := s.swarm.Deliberate(ctx, topic)
	if err != nil {
		return "", err
	}
	if result.TotalTokens > 0 {
		_ = s.db.RecordTokenUsage(ctx, "nvidia-swarm", "nemotron-council", 0, 0, result.TotalTokens)
	}
	return result.FormatTelegramHUD(), nil
}

func (s *Server) tokenUsage(ctx context.Context, _ tools.Input) (string, error) {
	now := time.Now().In(s.cfg.Location)
	stats, err := s.db.GetTokenStats(ctx, now.Format("2006-01-02"), now.Format("2006-01"))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("📊 *Consumo e Limites de Tokens (ATLAS)*\n\n"+
		"• *Hoje:* *%d* tokens\n"+
		"• *Este Mês:* *%d* tokens\n\n"+
		"🤖 *Por Provedor:*\n"+
		"• Groq LPU (Rápido): *%d* tokens\n"+
		"• NVIDIA NIM (Deep/Nemotron): *%d* tokens\n\n"+
		"⚙️ *Limites de Segurança:*\n"+
		"• Teto Resposta Rápida: *%d* tokens\n"+
		"• Teto Análise Pesada: *%d* tokens\n"+
		"• Orçamento configurado de pesquisa: *%d* tokens (sujeito ao limite do provedor)\n"+
		"• Janela de Histórico: últimas *%d* mensagens",
		stats.TotalHoje, stats.TotalMes, stats.TotalGroq, stats.TotalNv,
		s.cfg.MaxTokensQuick, s.cfg.MaxTokensHeavy, s.cfg.MaxTokensResearch, s.cfg.HistoryLimit), nil
}

// sendBackup sends the local SQLite file; on Turso it explains where backups live.
func (s *Server) sendBackup(ctx context.Context, _ tools.Input) (string, error) {
	if s.cfg.TursoDatabaseURL != "" {
		return "O banco está no Turso. Este comando não exporta arquivo local; a configuração de snapshots e backups deve ser consultada no provedor.", nil
	}
	caption := fmt.Sprintf("🛡️ Backup solicitado em %s", time.Now().In(s.cfg.Location).Format("2006-01-02 15:04:05"))
	if err := s.tg.SendDocument(ctx, s.cfg.TelegramChatID, s.cfg.DBPath, caption); err != nil {
		return "", errors.New("⚠️ Falha ao gerar o arquivo de backup.")
	}
	return "🛡️ Arquivo de backup do banco de dados enviado acima.", nil
}
