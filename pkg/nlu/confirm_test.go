package nlu

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"atlas/pkg/database"
)

func TestConfirmCommandUsesContextAndVerdict(t *testing.T) {
	client := NewClient("test", "", "", 450, 350, 500)
	verdict := `{"aprovado":true}`
	var request ChatCompletionRequest
	client.httpClient.Transport = catalogTransport(func(r *http.Request) (*http.Response, error) {
		request = ChatCompletionRequest{}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(verdict)
		return providerResponse(200, `{"choices":[{"finish_reason":"stop","message":{"content":`+string(body)+`}}]}`), nil
	})
	history := []database.ChatMessage{{Role: "user", Content: "vou almoçar com o Gago amanhã"}, {Role: "assistant", Content: "Anotado."}}
	ok, _, err := client.ConfirmCommand(context.Background(), "crie um lembrete meio dia e vinte, almoçar com o Gago", "criar lembrete único às 12:20", history)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if len([]rune(request.Messages[0].Content)) > 1200 || request.ResponseFormat == nil {
		t.Fatal("validação deve ser curta e estruturada")
	}
	last := request.Messages[len(request.Messages)-1]
	if last.Role != "user" || !strings.Contains(last.Content, "12:20") || !strings.Contains(request.Messages[1].Content, "Gago amanhã") {
		t.Fatal("proposta ou histórico ausente", request.Messages)
	}
	for i := 2; i < len(request.Messages); i++ {
		if request.Messages[i].Role == request.Messages[i-1].Role {
			t.Fatal("papéis não alternam", request.Messages)
		}
	}
	verdict = `{"aprovado":false,"motivo":"é um fato"}`
	if ok, reason, err := client.ConfirmCommand(context.Background(), "lembra que almoço meio dia", "criar lembrete", nil); err != nil || ok || reason != "é um fato" {
		t.Fatal(ok, reason, err)
	}
	verdict = `não sei`
	if _, _, err := client.ConfirmCommand(context.Background(), "x", "y", nil); err == nil {
		t.Fatal("resposta sem veredito aceita")
	}
}
