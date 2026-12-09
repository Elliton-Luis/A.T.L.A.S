package server

// Monthly bills: listing and due-date tracking.
import (
	"context"
	"fmt"
	"strings"
	"time"
)

func (s *Server) formatContasList(ctx context.Context) string {
	contas, err := s.db.GetActiveContas(ctx)
	if err != nil || len(contas) == 0 {
		return "💳 *Contas e Assinaturas*\n\nNenhuma conta cadastrada no momento.\n\n_Para adicionar, envie:_ `/conta Netflix dia 10 55.90` _ou em linguagem natural:_ 'anotar conta nubank dia 15 valor 400'."
	}

	now := time.Now().In(s.cfg.Location)
	currMonthStr := now.Format("2006-01")
	todayMidnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, s.cfg.Location)

	var sb strings.Builder
	sb.WriteString("💳 *Contas e Assinaturas Monitoradas*\n")
	sb.WriteString("_(Avisos contínuos a partir de 3 dias antes do vencimento)_\n\n")

	for _, c := range contas {
		year := now.Year()
		month := now.Month()
		day := c.DiaVencimento
		maxDays := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
		if day > maxDays {
			day = maxDays
		}
		dueDate := time.Date(year, month, day, 0, 0, 0, 0, s.cfg.Location)
		diffDays := int(dueDate.Sub(todayMidnight).Hours() / 24)

		var statusBadge string
		if c.UltimoMesPago != nil && *c.UltimoMesPago == currMonthStr {
			statusBadge = "🟢 Pago este mês"
		} else {
			switch {
			case diffDays < 0:
				statusBadge = fmt.Sprintf("🔴 Venceu há %d dia(s)", -diffDays)
			case diffDays == 0:
				statusBadge = "🚨 VENCE HOJE!"
			case diffDays == 1:
				statusBadge = "⏳ Vence amanhã!"
			case diffDays <= 3:
				statusBadge = fmt.Sprintf("⚠️ Faltam %d dias", diffDays)
			default:
				statusBadge = fmt.Sprintf("📅 Faltam %d dias", diffDays)
			}
		}

		valorStr := ""
		if c.Valor > 0 {
			valorStr = fmt.Sprintf(" — R$ %.2f", c.Valor)
		}

		sb.WriteString(fmt.Sprintf("• [%d] *%s*%s\n  🗓️ Dia %02d | Status: %s\n\n",
			c.ID, c.Descricao, valorStr, c.DiaVencimento, statusBadge))
	}

	sb.WriteString("_Comandos úteis:_\n")
	sb.WriteString("👉 `/pagar <nome>` — Marcar conta paga neste mês\n")
	sb.WriteString("👉 `/apagar_conta <nome>` — Remover do monitoramento\n")
	sb.WriteString("👉 `/conta <nome> dia <dia> [valor]` — Adicionar nova conta")

	return sb.String()
}
