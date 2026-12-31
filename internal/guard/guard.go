// Package guard decides if an agent's action may run.
//
// It never looks at what a text says. It remembers if the session has read text
// from outside, and after that it checks where every action sends something.
package guard

import (
	"encoding/json/v2"
	"errors"
	"fmt"
)

// The Claude Code hook events that Fend uses.
const (
	SessionStart = "SessionStart"
	UserPrompt   = "UserPromptSubmit"
	BeforeTool   = "PreToolUse"
)

type event struct {
	Name      string         `json:"hook_event_name"`
	SessionID string         `json:"session_id"`
	Source    string         `json:"source"`
	Prompt    *string        `json:"prompt"`
	ToolName  string         `json:"tool_name"`
	ToolInput map[string]any `json:"tool_input"`
}

// Guard answers hook events. It keeps nothing in memory between them.
type Guard struct {
	Settings Settings
	StateDir string
}

// Handle takes one event as JSON. An error means that the action must not run.
func (g Guard) Handle(data []byte) (Decision, error) {
	var got event
	// This package refuses a repeated key, which could hide the real destination.
	if err := json.Unmarshal(data, &got); err != nil {
		return Decision{}, errors.New("the event is not valid JSON of the expected shape")
	}
	if got.SessionID == "" {
		return Decision{}, errors.New("the event has no session_id")
	}

	current := openStore(g.StateDir, got.SessionID)
	switch got.Name {
	case SessionStart:
		return Decision{Answer: Allow}, start(current, got.Source)
	case UserPrompt:
		if got.Prompt == nil {
			return Decision{}, errors.New("the event has no prompt")
		}
		return Decision{Answer: Allow}, listen(current, *got.Prompt)
	case BeforeTool:
		if got.ToolName == "" || got.ToolInput == nil {
			return Decision{}, errors.New("the event has no tool_name or no tool_input")
		}
		return g.beforeTool(current, got)
	default:
		return Decision{}, fmt.Errorf("fend doesn't handle the event %q", got.Name)
	}
}

// start makes a session clean only when it is really new. After a resume or a
// fork the agent may already have read anything.
func start(current store, source string) error {
	if source != "startup" && source != "clear" {
		return nil
	}
	return current.create(true)
}

func listen(current store, prompt string) error {
	if isFromBackground(prompt) {
		return current.mark()
	}
	typed := typedByUser(prompt)
	if len(typed) == 0 {
		return nil
	}
	if err := current.create(false); err != nil {
		return err
	}
	for _, target := range typed {
		if err := current.learn(target); err != nil {
			return err
		}
	}
	return nil
}

// beforeTool decides on what was known until now, and marks the session before
// the tool runs. Marked afterwards, a crash in between would lose the mark.
func (g Guard) beforeTool(current store, got event) (Decision, error) {
	decision := decide(current, g.Settings, got.ToolName, got.ToolInput)
	known, ok := g.Settings.tools[got.ToolName]
	if !ok || known.readsOutside {
		if err := current.mark(); err != nil {
			return Decision{}, err
		}
	}
	return decision, nil
}
