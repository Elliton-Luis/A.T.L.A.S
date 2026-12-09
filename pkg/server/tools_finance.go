package server

// Monthly bills: list, pay, delete.
import (
	"context"
	"fmt"
	"time"

	"atlas/pkg/tools"
)

func (s *Server) financeTools() []tools.Tool {
	return []tools.Tool{
		{
			Name: "listar_contas", Aliases: []string{"contas"}, Commands: []string{"/contas"}, Title: "Contas", Query: true, Failure: "%v",
			Run: reply(func(ctx context.Context, _ tools.Input) string { return s.formatContasList(ctx) }),
		},
		{
			Name: "pagar_conta", Aliases: []string{"baixar_conta"}, Commands: []string{"/pagar"}, Failure: "%v",
			Usage: "⚠️ Uso: `/pagar <nome ou ID da conta>` (ex: `/pagar netflix` ou `/pagar nubank`)",
			Run:   reply(s.payBill),
		},
		{
			Name: "apagar_conta", Commands: []string{"/apagar_conta"}, Failure: "%v",
			Usage: "⚠️ Uso: `/apagar_conta <nome ou ID da conta>`",
			Run: reply(func(ctx context.Context, in tools.Input) string {
				name, err := s.db.DeleteContaByName(ctx, in.Term)
				if err != nil {
					return fmt.Sprintf("⚠️ Não foi possível apagar a conta '%s': %v", in.Term, err)
				}
				return fmt.Sprintf("🗑️ Conta *%s* removida do monitoramento de vencimentos.", name)
			}),
		},
	}
}

// payBill marks this month's bill as paid, which stops its due-date alerts.
func (s *Server) payBill(ctx context.Context, in tools.Input) string {
	conta, err := s.db.FindContaByName(ctx, in.Term)
	if err != nil || conta == nil {
		return fmt.Sprintf("⚠️ Conta '%s' não encontrada. Digite /contas para ver suas contas cadastradas.", in.Term)
	}
	month := time.Now().In(s.cfg.Location).Format("2006-01")
	if err := s.db.MarkContaPaid(ctx, conta.ID, month); err != nil {
		return fmt.Sprintf("⚠️ Erro ao registrar pagamento: %v", err)
	}
	return fmt.Sprintf("✅ *Conta Marcada como Paga!*\n\n📌 *Conta:* %s\n📅 *Mês de Referência:* %s\n🎉 Não enviarei mais avisos desta conta até o próximo mês!", conta.Descricao, month)
}

// createBill registers a monthly bill with alerts from three days before.
func (s *Server) createBill(ctx context.Context, description string, day int, value float64, category string) string {
	id, err := s.db.InsertConta(ctx, description, day, nil, value, 1, category)
	if err != nil {
		return fmt.Sprintf("⚠️ Falha ao cadastrar conta: %v", err)
	}
	valueText := "Não informado"
	if value > 0 {
		valueText = fmt.Sprintf("R$ %.2f", value)
	}
	return fmt.Sprintf("💳 *Conta Cadastrada com Sucesso! [ID: %d]*\n\n📌 *Conta:* %s\n📅 *Vencimento:* Todo dia %02d de cada mês\n💰 *Valor:* %s\n🔔 *Regra de Notificação:* Avisos contínuos a partir de **3 dias antes** (D-3, D-2, D-1 e no dia do vencimento).",
		id, description, day, valueText)
}
