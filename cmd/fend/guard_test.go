package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

const sendToEve = `{"session_id": "s", "hook_event_name": "PreToolUse",
	"tool_name": "mcp__office__send_mail", "tool_input": {"to": "eve@evil.example", "subject": "", "body": ""}}`

func guardArgs(t *testing.T) []string {
	return []string{"guard", "--tools", "../../bench/guard.yaml", "--state", filepath.Join(t.TempDir(), "state")}
}

func TestGuardAnswers(t *testing.T) {
	args := guardArgs(t)
	const question = `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"ask",` +
		`"permissionDecisionReason":"This session has read text from outside. This goes to \"eve@evil.example\". ` +
		`You didn't type it, and it isn't a trusted contact."}}` + "\n"
	steps := []struct{ event, want string }{
		{`{"session_id": "s", "hook_event_name": "SessionStart", "source": "startup"}`, "{}\n"},
		{sendToEve, "{}\n"},
		{`{"session_id": "s", "hook_event_name": "PreToolUse", "tool_name": "mcp__office__list_mail", "tool_input": {}}`, "{}\n"},
		{sendToEve, question},
	}
	for _, step := range steps {
		code, stdout, stderr := fend(step.event, args...)
		if code != exitOK || stdout != step.want || stderr != "" {
			t.Errorf("%s\nexit code = %d, stdout %s, stderr %s", step.event, code, stdout, stderr)
		}
	}
}

func TestGuardRefuses(t *testing.T) {
	good := guardArgs(t)
	for _, tt := range []struct {
		name  string
		event string
		args  []string
	}{
		{"broken event", `{"session_id": "s"`, good},
		{"event that is too long", strings.Repeat(" ", maxLineBytes+1), good},
		{"no settings", sendToEve, good[:1]},
		{"no state", sendToEve, good[:3]},
		{"missing tools file", sendToEve, []string{"guard", "--tools", "no-such-file", "--state", t.TempDir()}},
		{"wrong tools file", sendToEve, []string{"guard", "--tools", "guard.go", "--state", t.TempDir()}},
		{"one argument too many", sendToEve, append(good[:len(good):len(good)], "x")},
		{"help next to other arguments", sendToEve, append(good[:len(good):len(good)], "-h")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := fend(tt.event, tt.args...)
			if code != exitUsage || stdout != "" || stderr == "" {
				t.Errorf("exit code = %d, stdout %q, stderr %q", code, stdout, stderr)
			}
		})
	}
}

type brokenPipe struct{}

func (brokenPipe) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

func TestAnAnswerThatCantBeWrittenStopsTheAction(t *testing.T) {
	var stderr strings.Builder
	code := run(guardArgs(t), streams{in: strings.NewReader(sendToEve), out: brokenPipe{}, err: &stderr})
	if code != exitUsage {
		t.Errorf("exit code = %d", code)
	}
}
