package server

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"atlas/pkg/finance"
	"atlas/pkg/nlu"
	"atlas/pkg/synonyms"
)

var decimalExpense = regexp.MustCompile(`^[0-9]+(?:[,.][0-9]{1,2})?$`)

func (s *Server) recordExpenses(ctx context.Context, entries []nlu.ExpenseInput) string {
	if len(entries) == 0 || len(entries) > 12 {
		return "Informe de 1 a 12 gastos com valor e descrição."
	}
	var replies []string
	today := s.today()
	for i, entry := range entries {
		desc, category := strings.TrimSpace(entry.Descricao), strings.ToLower(strings.TrimSpace(entry.Categoria))
		amount := strings.TrimSpace(entry.Valor)
		cents, moneyErr := finance.ParseMoney(amount)
		date, dateErr := s.taskDate(entry.Data)
		if !decimalExpense.MatchString(amount) || moneyErr != nil || cents <= 0 || desc == "" || utf8.RuneCountInString(desc) > 200 || dateErr != nil || date > today {
			replies = append(replies, fmt.Sprintf("Item %d não registrado: informe descrição, valor positivo e data não futura.", i+1))
			continue
		}
		if category == "" || utf8.RuneCountInString(category) > 40 {
			category = "outros"
		}
		if err := s.db.InsertExpense(ctx, date, desc, category, cents); err != nil {
			replies = append(replies, fmt.Sprintf("Item %d: não consegui confirmar a gravação.", i+1))
			continue
		}
		replies = append(replies, fmt.Sprintf("Registrado: %s, %s (%s).", desc, finance.Money(cents), date))
	}
	return strings.Join(replies, "\n")
}

func (s *Server) expensesTotal(ctx context.Context, day string) string {
	date, err := s.taskDate(day)
	if err != nil {
		return err.Error()
	}
	total, err := s.db.ExpenseTotal(ctx, date)
	if err != nil {
		return "Não consegui consultar os gastos."
	}
	return fmt.Sprintf("Gastos registrados em %s: %s.", date, finance.Money(total))
}

func expenseFastPath(text string) (string, bool) {
	words := synonyms.TokenizeAndCanonicalize(text)
	day, query, expense := "hoje", false, false
	for _, word := range words {
		switch word {
		case "quanto", "total":
			query = true
		case "gasto":
			expense = true
		case "hoje", "ontem":
			day = word
		case "eu", "meus", "de", "o", "qual", "foi", "dos":
		default:
			return "", false
		}
	}
	return "/gastos " + day, query && expense
}
