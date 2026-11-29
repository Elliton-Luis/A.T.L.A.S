package server

import (
	"context"
	"strings"
	"testing"

	"atlas/pkg/nlu"
	"atlas/pkg/telegram"
)

func TestSpokenExpensesAreStoredAndTotaledLocally(t *testing.T) {
	s := automationServer(t)
	s.nluClient = nlu.NewClient("test", "", "", 450, 350, 500)
	calls := mockPersonalAPI(t, `{"tipo":"acao","acao":"registrar_gastos","despesas":[{"descricao":"almoço","valor":"15,00","categoria":"alimentação"},{"descricao":"transporte","valor":"10,01"}]}`)
	ctx := context.Background()
	for _, text := range []string{"Gastei quinze com almoço e dez reais e um centavo com transporte.", "Quanto gastei hoje?"} {
		s.processIncomingMessage(ctx, &telegram.Message{Chat: telegram.Chat{ID: 7}, Text: text})
	}
	history, err := s.db.GetRecentHistory(ctx, 1)
	if err != nil || len(history) != 1 || !strings.Contains(history[0].Content, "R$ 25,01") || *calls != 1 {
		t.Fatalf("histórico=%v chamadas=%d erro=%v", history, *calls, err)
	}
}

func TestExpenseBatchReportsPartialFailure(t *testing.T) {
	s := automationServer(t)
	ctx := context.Background()
	reply := s.executeAppAction(ctx, &nlu.IntentResult{Acao: "registrar_gastos", Despesas: []nlu.ExpenseInput{
		{Descricao: "lanche", Valor: "0"}, {Descricao: "ônibus", Valor: "4,35", Data: "ontem"},
	}})
	if !strings.Contains(reply, "Item 1 não registrado") || !strings.Contains(reply, "ônibus, R$ 4,35") {
		t.Fatal(reply)
	}
	if got := s.expensesTotal(ctx, "ontem"); !strings.Contains(got, "R$ 4,35") {
		t.Fatal(got)
	}
	if got := s.expensesTotal(ctx, "hoje"); !strings.Contains(got, "R$ 0,00") {
		t.Fatal(got)
	}
}
