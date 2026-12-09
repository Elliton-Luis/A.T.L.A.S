// Package tools is the single description of every ATLAS tool. Each entry
// point (slash command, AI intent, scheduled routine, briefing section,
// sequence step) looks the tool up here instead of keeping its own list, so
// adding a tool is one registration and nothing can fall out of sync.
package tools

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
)

// Input is what any entry point hands to a tool.
type Input struct {
	Term string // free argument: topic, reference, filters, command text
	URL  string
	Date string // YYYY-MM-DD or a spoken day; empty = the tool default
	ID   int64  // record chosen by the AI (idea, event…); 0 = none
}

// Tool describes one capability. Only Name and Run are required.
type Tool struct {
	Name     string   // canonical action name used by the AI and stored routines
	Aliases  []string // other action names accepted (AI variants, legacy data)
	Commands []string // slash commands, e.g. "/liturgia"

	Title   string // briefing section title; empty = not offered in the briefing
	Routine string // scheduled routine name; empty = cannot be scheduled
	Query   bool   // read-only: may run inside a sequence of consultations
	Daily   bool   // same content all day: briefing may reuse a cached copy

	Heading string // prefix for chat replies, e.g. "📈 *Mercado*\n"
	Failure string // chat reply on error; "%v" receives the error
	Typing  bool   // show "typing…" before slow lookups
	DateArg bool   // the slash command argument is a date ("/agenda amanhã")
	Usage   string // slash command reply when the argument is missing
	Notice  string // sent before a slow run; "%s" receives the argument

	Run func(ctx context.Context, in Input) (string, error)
}

// Registry indexes tools by action name, alias and command.
type Registry struct {
	list      []*Tool
	byName    map[string]*Tool
	byCommand map[string]*Tool
}

func NewRegistry() *Registry {
	return &Registry{byName: map[string]*Tool{}, byCommand: map[string]*Tool{}}
}

// Add registers a tool; a repeated name, alias or command is a programming
// error and panics at startup (covered by tests), never at request time.
func (r *Registry) Add(tool Tool) {
	if tool.Name == "" || tool.Run == nil {
		panic("tools: tool without name or Run")
	}
	t := &tool
	for _, name := range append([]string{t.Name}, t.Aliases...) {
		if _, taken := r.byName[name]; taken {
			panic("tools: duplicate action " + name)
		}
		r.byName[name] = t
	}
	for _, cmd := range t.Commands {
		if _, taken := r.byCommand[cmd]; taken {
			panic("tools: duplicate command " + cmd)
		}
		r.byCommand[cmd] = t
	}
	r.list = append(r.list, t)
}

// Lookup finds a tool by action name or alias.
func (r *Registry) Lookup(action string) (*Tool, bool) {
	t, ok := r.byName[strings.TrimSpace(action)]
	return t, ok
}

// Command finds a tool by slash command (lowercase, with "/").
func (r *Registry) Command(cmd string) (*Tool, bool) {
	t, ok := r.byCommand[strings.ToLower(cmd)]
	return t, ok
}

// All returns the tools in registration order.
func (r *Registry) All() []*Tool { return append([]*Tool(nil), r.list...) }

// Actions lists every accepted action name, sorted.
func (r *Registry) Actions() []string {
	names := make([]string, 0, len(r.byName))
	for name := range r.byName {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// NoticeFor is the progress message for an argument, or empty.
func (t *Tool) NoticeFor(argument string) string {
	if strings.Contains(t.Notice, "%s") {
		return fmt.Sprintf(t.Notice, argument)
	}
	return t.Notice
}

// CommandInput builds the input of a slash command from its argument.
func (t *Tool) CommandInput(argument string) Input {
	in := Input{Term: argument}
	if t.DateArg {
		in.Date = argument
	}
	return in
}

// Run executes a tool and returns its raw content (briefing, routines).
func (r *Registry) Run(ctx context.Context, action string, in Input) (string, error) {
	t, ok := r.Lookup(action)
	if !ok {
		return "", fmt.Errorf("ferramenta desconhecida: %s", action)
	}
	return t.Run(ctx, in)
}

// Reply executes a tool for a chat reply: heading on success, the tool's
// failure message on error. ok is false when the action is not registered.
func (r *Registry) Reply(ctx context.Context, action string, in Input) (string, bool) {
	t, ok := r.Lookup(action)
	if !ok {
		return "", false
	}
	text, err := t.Run(ctx, in)
	if err != nil {
		log.Printf("[Ferramenta %s] %v", t.Name, err)
		return t.failure(err), true
	}
	return t.Heading + text, true
}

func (t *Tool) failure(err error) string {
	if t.Failure == "" {
		return fmt.Sprintf("⚠️ Não foi possível concluir %s agora.", t.Name)
	}
	if strings.Contains(t.Failure, "%v") {
		return fmt.Sprintf(t.Failure, err)
	}
	return t.Failure
}
