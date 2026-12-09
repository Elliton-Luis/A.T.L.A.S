package nlu

import (
	"context"
	"encoding/json"
	"fmt"

	"atlas/pkg/database"
)

const confirmPrompt = `Você valida a interpretação local de um pedido ao assistente ATLAS antes de executá-la.
Considere a mensagem atual e o histórico recente. Responda EXCLUSIVAMENTE com JSON: {"aprovado":true} ou {"aprovado":false,"motivo":"curto"}.
Aprove somente se a ação proposta executa exatamente o que o usuário pediu agora: mesma intenção, mesma mensagem e mesmo horário/dia.
Reprove se o pedido for outra coisa (fato sobre o usuário, compromisso de agenda, recorrência, pergunta, negação, hipótese, citação), se responder a uma pergunta do histórico de outro assunto, ou se a mensagem ou o horário estiverem errados.`

// ConfirmCommand asks the model to approve a command parsed locally from
// natural language, using the conversation context. It is a short call: the
// heavy intent prompt is only used when the proposal is rejected.
func (c *Client) ConfirmCommand(ctx context.Context, text, proposal string, history []database.ChatMessage) (bool, string, error) {
	if !c.HasProvider() {
		return false, "", ErrNoProvider
	}
	user := fmt.Sprintf("Mensagem atual: %s\nAção proposta: %s", text, proposal)
	messages := []ChatMessagePayload{{Role: "system", Content: confirmPrompt}}
	messages = append(messages, buildCleanHistory(trimIntentHistory(history), "")...)
	if len(messages) > 1 && messages[len(messages)-1].Role == "user" {
		// Keep strict alternation: the proposal is the final user turn.
		messages = append(messages, ChatMessagePayload{Role: "assistant", Content: "(sem resposta registrada)"})
	}
	messages = append(messages, ChatMessagePayload{Role: "user", Content: user})
	res, err := c.doRequest(ctx, ChatCompletionRequest{
		Model:       c.groqModel,
		Messages:    messages,
		Temperature: 0,
		MaxTokens:   c.maxTokensQuick,
		Structured:  true,
	})
	if err != nil {
		return false, "", err
	}
	var verdict struct {
		Aprovado bool   `json:"aprovado"`
		Motivo   string `json:"motivo"`
	}
	match := jsonBlockRegex.FindString(res.Text)
	if match == "" || json.Unmarshal([]byte(match), &verdict) != nil {
		return false, "", fmt.Errorf("validação sem veredito JSON")
	}
	return verdict.Aprovado, verdict.Motivo, nil
}
