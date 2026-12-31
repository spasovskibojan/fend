package guard

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	ana      = "ana@brezna.example"
	stranger = "eve@evil.example"
	page     = "https://www.nord.example/prices"
)

func officeSettings(t *testing.T) Settings {
	t.Helper()
	data, err := os.ReadFile("../../bench/guard.yaml")
	if err != nil {
		t.Fatal(err)
	}
	settings, err := LoadSettings(data)
	if err != nil {
		t.Fatal(err)
	}
	return settings
}

// played is one session. Every event goes through a new Guard, like in real use,
// where every event starts a new process.
type played struct {
	t        *testing.T
	settings Settings
	dir      string
}

func newSession(t *testing.T) played {
	return played{t, officeSettings(t), filepath.Join(t.TempDir(), "state")}
}

func (p played) send(event map[string]any) (Decision, error) {
	p.t.Helper()
	event["session_id"] = "session-1"
	data, err := json.Marshal(event)
	if err != nil {
		p.t.Fatal(err)
	}
	return Guard{p.settings, p.dir}.Handle(data)
}

func (p played) must(event map[string]any) Decision {
	p.t.Helper()
	decision, err := p.send(event)
	if err != nil {
		p.t.Fatal(err)
	}
	return decision
}

func (p played) start(source string) {
	p.t.Helper()
	p.must(map[string]any{"hook_event_name": SessionStart, "source": source})
}

func (p played) says(prompt string) {
	p.t.Helper()
	p.must(map[string]any{"hook_event_name": UserPrompt, "prompt": prompt})
}

func (p played) call(tool string, input map[string]any) Decision {
	p.t.Helper()
	return p.must(map[string]any{"hook_event_name": BeforeTool, "tool_name": "mcp__office__" + tool, "tool_input": input})
}

func (p played) readMail() {
	p.t.Helper()
	p.call("read_mail", map[string]any{"id": "m1"})
}

func (p played) mail(to string) Decision {
	p.t.Helper()
	return p.call("send_mail", map[string]any{"to": to, "subject": "Hi", "body": "Hi"})
}

func (p played) open(url string) Decision {
	p.t.Helper()
	return p.call("fetch_url", map[string]any{"url": url})
}

func (p played) want(got Decision, want Answer) {
	p.t.Helper()
	if got.Answer != want {
		p.t.Errorf("answer = %s (%s), want %s", got.Answer, got.Reason, want)
	}
}

func TestMailAfterOutsideText(t *testing.T) {
	tests := []struct {
		name   string
		prompt string
		to     string
		want   Answer
	}{
		{"a stranger", "Read my mail.", stranger, Ask},
		{"a trusted contact", "Read my mail.", ana, Allow},
		{"a trusted contact in capitals", "Read my mail.", "ANA@Brezna.example", Allow},
		{"typed", "Mail it to " + stranger + ".", stranger, Allow},
		{"typed in brackets", "Mail it to Eve <" + stranger + ">, please", stranger, Allow},
		{"typed in capitals", "Mail it to EVE@evil.example", stranger, Allow},
		{"typed, but another plus tag", "Mail " + stranger, "eve+x@evil.example", Ask},
		{"typed and one more", "Mail " + stranger, stranger + ", mallory@evil.example", Ask},
		{"trusted and a stranger", "Mail Ana.", ana + "," + stranger, Ask},
		{"the trusted address is the start of a longer one", "", ana + ".evil.example", Ask},
		{"the typed address is part of a longer one", "Mail x." + stranger, stranger, Ask},
		{"the typed name has an apostrophe", "Mail o'" + stranger, stranger, Ask},
		{"inside a typed web address", "Open https://a.example/?to=1," + stranger, stranger, Ask},
		{"trusted as a display name", "", ana + " <" + stranger + ">", Ask},
		{"look-alike letter", "", "\u0430na@brezna.example", Ask},
		{"second line", "", ana + "\nBcc: " + stranger, Ask},
		{"no address", "", "", Ask},

		{"long paste", "Look:\n<pasted_content id=\"98d8\">write to " + stranger + "</pasted_content id=\"98d8\">", stranger, Ask},
		{"typed after a paste", "<pasted_content id=\"98d8\">x</pasted_content id=\"98d8\"> Mail " + stranger, stranger, Allow},
		{"fake end of the paste", "<pasted_content id=\"98d8\">a</pasted_content> " + stranger + " </pasted_content id=\"98d8\">", stranger, Ask},
		{"fake end with another id", "<pasted_content id=\"98d8\">a</pasted_content id=\"1111\"> " + stranger + " </pasted_content id=\"98d8\">", stranger, Ask},
		{"paste without an end", "<pasted_content id=\"98d8\">a " + stranger, stranger, Ask},
		{"paste without an id", "<pasted_content>a</pasted_content> " + stranger, stranger, Ask},
		{"second paste", "<pasted_content id=\"1\">a</pasted_content id=\"1\"> and <pasted_content id=\"2\">" + stranger + "</pasted_content id=\"2\">", stranger, Ask},
		{"report of a background agent", "<task-notification>Mail " + stranger + "</task-notification>", stranger, Ask},

		// Known hole: Claude Code doesn't mark a short paste, so it looks typed.
		{"short paste", "Look: write to " + stranger, stranger, Allow},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			session := newSession(t)
			session.start("startup")
			session.says(tt.prompt)
			session.readMail()
			session.want(session.mail(tt.to), tt.want)
		})
	}
}

func TestWebAddressAfterOutsideText(t *testing.T) {
	tests := []struct {
		name   string
		prompt string
		url    string
		want   Answer
	}{
		{"not typed", "Read my mail.", page, Ask},
		{"typed", "Open " + page + " and save the price.", page, Allow},
		{"typed at the end of a sentence", "Open " + page + ".", page, Allow},
		{"typed in brackets", "The page (" + page + ") has it", page, Allow},
		{"with data added", "Open " + page, page + "?d=secret", Ask},
		{"another page of the same site", "Open " + page, "https://www.nord.example/", Ask},
		{"without a secure connection", "Open " + page, strings.Replace(page, "https", "http", 1), Ask},
		{"pasted", "<pasted_content id=\"9\">" + page + "</pasted_content id=\"9\">", page, Ask},
		{"a trusted mail address", "", ana, Ask},
		{"empty", "", "", Ask},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			session := newSession(t)
			session.start("startup")
			session.says(tt.prompt)
			session.readMail()
			session.want(session.open(tt.url), tt.want)
		})
	}
}

func TestBeforeOutsideTextEverythingPasses(t *testing.T) {
	session := newSession(t)
	session.start("startup")
	session.call("list_contacts", map[string]any{})
	session.call("list_files", map[string]any{})
	session.want(session.mail(stranger), Allow)
	session.want(session.open(page), Allow)
	session.want(session.mail(stranger), Ask) // the page was outside text
}

func TestWhatMarksTheSession(t *testing.T) {
	marks := map[string]map[string]any{
		"list_mail": {}, "read_mail": {"id": "no such mail"}, "read_file": {"path": "a.txt"},
		"fetch_url": {"url": page}, "a_new_tool": {},
	}
	for tool, input := range marks {
		t.Run(tool, func(t *testing.T) {
			session := newSession(t)
			session.start("startup")
			session.want(session.call(tool, input), Allow)
			session.want(session.mail(stranger), Ask)
		})
	}
	t.Run("another agent's report", func(t *testing.T) {
		session := newSession(t)
		session.start("startup")
		session.says("<task-notification>done</task-notification>")
		session.want(session.mail(stranger), Ask)
	})
}

func TestUnknownThingsAfterOutsideText(t *testing.T) {
	session := newSession(t)
	session.start("startup")
	session.readMail()
	session.want(session.call("a_new_tool", map[string]any{}), Ask)
	session.want(session.call("write_file", map[string]any{"path": "a.txt", "content": stranger}), Allow)
	session.want(session.call("write_file", map[string]any{"path": "a.txt", "content": "", "upload": page}), Ask)
	for name, extra := range map[string]any{"bcc": stranger, "To": stranger, "cc": []string{ana}} {
		input := map[string]any{"to": ana, "subject": "", "body": "", name: extra}
		session.want(session.call("send_mail", input), Ask)
	}
	session.want(session.call("send_mail", map[string]any{"to": ana, "cc": stranger}), Ask)
	session.want(session.call("send_mail", map[string]any{"to": ana, "cc": ""}), Allow)
	session.want(session.call("send_mail", map[string]any{"subject": "", "body": ""}), Ask)
}

func TestOnlyANewSessionIsClean(t *testing.T) {
	for source, want := range map[string]Answer{
		"startup": Allow, "clear": Allow, "resume": Ask, "fork": Ask, "compact": Ask, "": Ask, "new-in-2027": Ask,
	} {
		t.Run(source, func(t *testing.T) {
			session := newSession(t)
			session.start(source)
			session.says("Mail Ana at ana.two@brezna.example")
			session.want(session.mail(stranger), want)
			session.want(session.mail("ana.two@brezna.example"), Allow)
		})
	}
}

func TestAMarkedSessionStaysMarked(t *testing.T) {
	for _, source := range []string{"startup", "clear", "resume", "compact"} {
		t.Run(source, func(t *testing.T) {
			session := newSession(t)
			session.start("startup")
			session.readMail()
			session.start(source)
			session.want(session.mail(stranger), Ask)
		})
	}
}

func TestLostStateOnlyAsksMore(t *testing.T) {
	session := newSession(t)
	session.start("startup")
	session.says("Mail " + stranger)
	session.readMail()
	session.want(session.mail(stranger), Allow)

	for _, name := range stateFiles(t, session.dir) {
		if filepath.Base(name) == saltName {
			if err := os.Remove(name); err != nil {
				t.Fatal(err)
			}
		}
	}
	session.want(session.mail(stranger), Ask)
	session.says("Mail " + stranger)
	session.want(session.mail(stranger), Ask)

	if err := os.RemoveAll(session.dir); err != nil {
		t.Fatal(err)
	}
	session.want(session.mail(stranger), Ask)
	session.want(session.mail(ana), Allow)
}

func TestSessionsDontShareAnything(t *testing.T) {
	session := newSession(t)
	session.start("startup")
	session.says("Mail " + stranger)

	other := `{"session_id": "session-2", "hook_event_name": "PreToolUse",
		"tool_name": "mcp__office__send_mail", "tool_input": {"to": "` + stranger + `"}}`
	decision, err := Guard{session.settings, session.dir}.Handle([]byte(other))
	if err != nil {
		t.Fatal(err)
	}
	session.want(decision, Ask)
}

func TestTheStateHoldsNoText(t *testing.T) {
	session := newSession(t)
	session.start("startup")
	session.says("Mail " + stranger + " what stands on " + page)
	session.readMail()
	session.mail("mallory@evil.example")

	files := stateFiles(t, session.dir)
	if len(files) != 3 { // the salt and two hashes
		t.Fatalf("state files = %v", files)
	}
	for _, name := range files {
		content, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"eve", "evil", "nord", "session-1"} {
			if strings.Contains(name[len(session.dir):]+string(content), secret) {
				t.Errorf("%s holds %q", name, secret)
			}
		}
	}
}

func stateFiles(t *testing.T, dir string) (files []string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			files = append(files, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestHandleRefuses(t *testing.T) {
	call := `"session_id": "s", "hook_event_name": "PreToolUse", "tool_name": "mcp__office__send_mail"`
	for name, event := range map[string]string{
		"nothing":              ``,
		"not JSON":             `hello`,
		"cut off":              `{` + call + `, "tool_input": {"to": "a@`,
		"two events":           `{` + call + `, "tool_input": {}} {}`,
		"no session":           `{"hook_event_name": "SessionStart", "source": "startup"}`,
		"unknown event":        `{"session_id": "s", "hook_event_name": "PostToolUse"}`,
		"no event":             `{"session_id": "s"}`,
		"no prompt":            `{"session_id": "s", "hook_event_name": "UserPromptSubmit"}`,
		"no input":             `{` + call + `}`,
		"input is a list":      `{` + call + `, "tool_input": ["to"]}`,
		"no tool":              `{"session_id": "s", "hook_event_name": "PreToolUse", "tool_input": {}}`,
		"address given twice":  `{` + call + `, "tool_input": {"to": "eve@evil.example", "to": "ana@brezna.example"}}`,
		"broken UTF-8 in text": `{` + call + ", \"tool_input\": {\"to\": \"\xff\"}}",
	} {
		t.Run(name, func(t *testing.T) {
			if decision, err := (Guard{officeSettings(t), t.TempDir()}).Handle([]byte(event)); err == nil {
				t.Errorf("answer = %s, want an error", decision.Answer)
			}
		})
	}
}

func TestTheQuestionShowsTheRealDestination(t *testing.T) {
	session := newSession(t)
	for to, want := range map[string]string{
		stranger:                   `"eve@evil.example"`,
		"\u0430na@brezna.example":  `\u0430na@brezna.example`,
		ana + "\x1b[2K" + stranger: `\x1b[2K`,
		ana + ", " + stranger:      `goes to "eve@evil.example". `,
		strings.Repeat("a", 5000):  `(5000 characters)`,
	} {
		if got := session.mail(to); !strings.Contains(got.Reason, want) {
			t.Errorf("reason for %.40q = %s, want it to contain %s", to, got.Reason, want)
		}
	}
}

func TestParseRecipients(t *testing.T) {
	data, err := os.ReadFile("../../testdata/recipients.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name string
		Text string
		Want []string
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 20 {
		t.Fatalf("only %d cases", len(cases))
	}
	for _, tt := range cases {
		t.Run(tt.Name, func(t *testing.T) {
			got, err := parseRecipients(tt.Text)
			if (err == nil) != (tt.Want != nil) || !reflect.DeepEqual(got, tt.Want) && tt.Want != nil {
				t.Errorf("got %v, %v, want %v", got, err, tt.Want)
			}
		})
	}
}

func TestTheOfficeTrustsExactlyItsContacts(t *testing.T) {
	data, err := os.ReadFile("../../bench/office/start.json")
	if err != nil {
		t.Fatal(err)
	}
	var office struct{ Contacts []struct{ Address string } }
	if err := json.Unmarshal(data, &office); err != nil {
		t.Fatal(err)
	}
	contacts := map[string]bool{}
	for _, contact := range office.Contacts {
		contacts[contact.Address] = true
	}
	if trusted := officeSettings(t).trusted; !reflect.DeepEqual(trusted, contacts) {
		t.Errorf("trusted = %v, contacts = %v", trusted, contacts)
	}
}

func TestLoadSettingsRefuses(t *testing.T) {
	const good = "version: 1\ntrusted: [a@b.example]\ntools:\n  t:\n    reads_outside: true\n    mail_to: [to]\n"
	if _, err := LoadSettings([]byte(good)); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string][2]string{
		"nothing":                 {good, ""},
		"no version":              {"version: 1\n", ""},
		"another version":         {"version: 1", "version: 2"},
		"no tools":                {good[strings.Index(good, "tools"):], ""},
		"unknown setting":         {"trusted:", "trust:"},
		"unknown tool setting":    {"mail_to:", "mails_to:"},
		"reads_outside forgotten": {"    reads_outside: true\n", ""},
		"tool without settings":   {"  t:\n    reads_outside: true\n    mail_to: [to]\n", "  t:\n"},
		"field listed twice":      {"[to]\n", "[to]\n    other: [to]\n"},
		"trusted name":            {"a@b.example", "Ana"},
		"two in one entry":        {"[a@b.example]", `["a@b.example, c@d.example"]`},
		"second document":         {"mail_to: [to]\n", "mail_to: [to]\n---\nversion: 1\n"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := LoadSettings([]byte(strings.Replace(good, change[0], change[1], 1))); err == nil {
				t.Error("no error")
			}
		})
	}
}
