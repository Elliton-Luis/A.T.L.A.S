package server

import (
	"strings"
	"testing"
	"time"

	"atlas/pkg/capabilities"
	"atlas/pkg/config"
	"atlas/pkg/nlu"
)

// Every tool must be known to the AI and to the capability catalog, so the
// assistant never answers that it lacks a tool it actually has (AGENTS.md 1.3).
func TestEveryToolIsDescribedToTheAI(t *testing.T) {
	s := &Server{cfg: &config.Config{Location: time.UTC}}
	prompt := nlu.FullIntentPrompt()
	var catalog []string
	for _, item := range capabilities.Catalog(capabilities.Runtime{AI: true}) {
		catalog = append(catalog, item.Actions...)
	}
	known := strings.Join(catalog, " ")
	for _, tool := range s.toolset().All() {
		if !strings.Contains(prompt, tool.Name) {
			t.Errorf("ferramenta %s ausente do prompt da IA", tool.Name)
		}
		if !strings.Contains(" "+known+" ", " "+tool.Name+" ") {
			t.Errorf("ferramenta %s ausente do catálogo de capacidades", tool.Name)
		}
	}
}

// Slash commands of tools must appear in /ajuda.
func TestToolCommandsAppearInHelp(t *testing.T) {
	s := &Server{cfg: &config.Config{Location: time.UTC}}
	var help strings.Builder
	for _, sector := range []string{"", "/organizar", "/proatividade", "/correio", "/fe", "/conhecimento", "/ferramentas", "/financas", "/sistema"} {
		help.WriteString(sectorHelp(sector))
	}
	for _, tool := range s.toolset().All() {
		if len(tool.Commands) > 0 && !strings.Contains(help.String(), tool.Commands[0]) {
			t.Errorf("comando %s (%s) ausente da ajuda", tool.Commands[0], tool.Name)
		}
	}
}
