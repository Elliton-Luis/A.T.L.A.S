package server

// Yes/no answers to destructive or replacing operations.
import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"atlas/pkg/database"
	"atlas/pkg/nlu"
)

func (s *Server) handlePendingConfirmation(ctx context.Context, chatID int64, inputText string, pending *database.ConfirmacaoPendente) (bool, string) {
	lower := strings.ToLower(strings.TrimSpace(inputText))
	clean := strings.Trim(lower, ".!?,;: ")

	isYes := clean == "sim" || clean == "s" || clean == "ss" || clean == "isso" ||
		clean == "pode" || clean == "pode apagar" || clean == "apaga" || clean == "apague" ||
		clean == "com certeza" || clean == "positivo" || clean == "correto" || clean == "exato" ||
		clean == "claro"

	isNo := clean == "não" || clean == "nao" || clean == "n" || clean == "nn" ||
		clean == "deixa" || clean == "cancela" || clean == "cancelar" || clean == "não apaga" ||
		clean == "nao apaga" || clean == "negativo" || clean == "errado"

	isKeepBoth := pending.Tipo == "substituir_evento" && (clean == "os dois" || clean == "ambos" || clean == "mantem os dois" || clean == "mantém os dois")

	if !isYes && !isNo && !isKeepBoth {
		return false, ""
	}

	defer func() {
		_ = s.db.DeletePendingConfirmation(ctx, chatID)
	}()

	switch pending.Tipo {
	case "substituir_evento":
		if isNo {
			return true, "👍 Entendido. Mantive o compromisso original sem alterações."
		}

		var intent nlu.IntentResult
		if err := json.Unmarshal([]byte(pending.NovoEventoJSON), &intent); err != nil {
			return true, "⚠️ Ocorreu um erro ao recuperar os dados do novo compromisso. Por favor, solicite novamente."
		}

		if isKeepBoth {
			return true, s.createEventoFromIntent(ctx, &intent)
		}
		intent.ID = pending.EventoID
		if old, err := s.db.GetEventoByID(ctx, pending.EventoID); err == nil && old != nil && old.Frequencia == "semanal" && intent.DiaSemana != nil && !equalWeekday(old.DiaSemana, intent.DiaSemana) {
			return true, "O dia proposto não corresponde à linha selecionada. Mantive os registros; consulte /agenda e indique o ID correto."
		}
		return true, s.alterEvents(ctx, &intent, "")

	case "limpar_agenda":
		if isNo {
			return true, "👍 Operação cancelada. Seus compromissos continuam intactos na agenda."
		}
		if isYes {
			total, err := s.db.ClearAllEventos(ctx)
			if err != nil {
				return true, "⚠️ Ocorreu um erro ao tentar limpar os compromissos."
			}
			return true, fmt.Sprintf("🗑️ Agenda limpa com sucesso. Todos os *%d* compromissos foram removidos.", total)
		}
		return true, "⚠️ Confirmação não compreendida. Por segurança, sua agenda foi mantida intacta."

	case "limpar_lembretes", "limpar_automacoes":
		if isNo {
			return true, "Operação cancelada. Lembretes e automações foram mantidos."
		}
		if isYes {
			kind := "lembrete"
			if pending.Tipo == "limpar_automacoes" {
				kind = "automacao"
			}
			return true, s.clearScheduledConfirmation(ctx, kind, pending.NovoEventoJSON)
		}
		return true, "⚠️ Confirmação não compreendida. Por segurança, seus lembretes foram mantidos intactos."

	case "limpar_tudo":
		if isNo {
			return true, "👍 Operação cancelada. Seus compromissos e lembretes continuam intactos."
		}
		if isYes {
			totalEv, _ := s.db.ClearAllEventos(ctx)
			totalRt, _ := s.db.ClearAllRoutines(ctx)
			return true, fmt.Sprintf("🗑️ *Sistema completamente limpo!*\nForam removidos *%d* compromisso(s) e *%d* lembrete(s).", totalEv, totalRt)
		}
		return true, "⚠️ Confirmação não compreendida. Seus dados foram mantidos intactos por segurança."
	}

	return false, ""
}
