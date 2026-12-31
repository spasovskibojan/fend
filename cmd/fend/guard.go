package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/spasovskibojan/fend/internal/guard"
)

// hookAnswer is what Claude Code reads. An empty one means that Fend has nothing
// against the action. Saying "allow" would switch off the user's own permission
// question.
type hookAnswer struct {
	Output *hookOutput `json:"hookSpecificOutput,omitempty"`
}

type hookOutput struct {
	Event    string       `json:"hookEventName"`
	Decision guard.Answer `json:"permissionDecision"`
	Reason   string       `json:"permissionDecisionReason"`
}

// runGuard answers one hook event. With exit code 0 only a complete answer
// protects, so every problem ends with exitUsage, which stops the action.
func runGuard(args []string, std streams) int {
	flags := flag.NewFlagSet("guard", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	toolsPath := flags.String("tools", "", "")
	stateDir := flags.String("state", "", "")
	err := flags.Parse(args)
	switch {
	case errors.Is(err, flag.ErrHelp) && len(args) > 1:
		return usageError(std, errors.New("-h must be the only argument: nothing was checked"))
	case err != nil:
		return usageError(std, err)
	case *toolsPath == "" || *stateDir == "" || flags.NArg() > 0:
		return usageError(std, errors.New("guard needs --tools FILE and --state DIR, and nothing else"))
	}

	decision, err := decideEvent(*toolsPath, *stateDir, std.in)
	if err != nil {
		return fail(std, err)
	}
	if err := writeJSON(std.out, answerFor(decision)); err != nil {
		return fail(std, err)
	}
	return exitOK
}

func decideEvent(toolsPath, stateDir string, input io.Reader) (guard.Decision, error) {
	file, err := os.ReadFile(toolsPath)
	if err != nil {
		return guard.Decision{}, err
	}
	settings, err := guard.LoadSettings(file)
	if err != nil {
		return guard.Decision{}, err
	}
	event, err := io.ReadAll(io.LimitReader(input, maxLineBytes+1))
	if err != nil {
		return guard.Decision{}, err
	}
	if len(event) > maxLineBytes {
		return guard.Decision{}, fmt.Errorf("the event is longer than %d bytes", maxLineBytes)
	}
	return guard.Guard{Settings: settings, StateDir: stateDir}.Handle(event)
}

func answerFor(decision guard.Decision) hookAnswer {
	if decision.Answer == guard.Allow {
		return hookAnswer{}
	}
	return hookAnswer{&hookOutput{Event: guard.BeforeTool, Decision: decision.Answer, Reason: decision.Reason}}
}
