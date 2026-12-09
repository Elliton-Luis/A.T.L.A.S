package tools

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRegistryResolvesAliasesCommandsAndReplies(t *testing.T) {
	r := NewRegistry()
	r.Add(Tool{Name: "mercado", Aliases: []string{"dolar"}, Commands: []string{"/mercado"}, Heading: "📈 ",
		Run: func(context.Context, Input) (string, error) { return "R$ 5", nil }})
	r.Add(Tool{Name: "agenda", Commands: []string{"/agenda"}, DateArg: true, Failure: "⚠️ falhou: %v",
		Run: func(_ context.Context, in Input) (string, error) { return "", errors.New(in.Date) }})

	if tool, ok := r.Lookup("dolar"); !ok || tool.Name != "mercado" {
		t.Fatal("alias não resolvido")
	}
	if text, ok := r.Reply(context.Background(), "dolar", Input{}); !ok || text != "📈 R$ 5" {
		t.Fatal(text)
	}
	tool, ok := r.Command("/AGENDA")
	if !ok {
		t.Fatal("comando não resolvido")
	}
	if text, _ := r.Reply(context.Background(), tool.Name, tool.CommandInput("amanha")); text != "⚠️ falhou: amanha" {
		t.Fatal(text)
	}
	if _, ok := r.Reply(context.Background(), "inexistente", Input{}); ok {
		t.Fatal("ação desconhecida tratada")
	}
	if raw, err := r.Run(context.Background(), "mercado", Input{}); err != nil || raw != "R$ 5" {
		t.Fatal("conteúdo bruto não deve ter cabeçalho:", raw, err)
	}
}

func TestRegistryRejectsDuplicates(t *testing.T) {
	run := func(context.Context, Input) (string, error) { return "", nil }
	for _, second := range []Tool{
		{Name: "a", Run: run},
		{Name: "b", Aliases: []string{"a"}, Run: run},
		{Name: "c", Commands: []string{"/a"}, Run: run},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("duplicata aceita: %+v", second.Name)
				}
			}()
			r := NewRegistry()
			r.Add(Tool{Name: "a", Commands: []string{"/a"}, Run: run})
			r.Add(second)
		}()
	}
}

func TestQueriesRegisterWithoutConflicts(t *testing.T) {
	r := NewRegistry()
	for _, tool := range Queries(time.UTC) {
		r.Add(tool)
	}
	if _, ok := r.Lookup("cotacao_dolar"); !ok {
		t.Fatal("briefings antigos com cotacao_dolar deixariam de funcionar")
	}
}
