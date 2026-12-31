package guard

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"go.yaml.in/yaml/v3"
)

const settingsVersion = 1

// Settings say what each tool does and whom the user trusts.
type Settings struct {
	trusted map[string]bool
	tools   map[string]tool
}

type tool struct {
	readsOutside bool
	fields       map[string]fieldKind
}

type fieldKind int

const (
	// harmless fields can't send the action anywhere.
	harmless fieldKind = iota
	mailTo
	opens
)

type settingsFile struct {
	Version int                 `yaml:"version"`
	Trusted []string            `yaml:"trusted"`
	Tools   map[string]toolFile `yaml:"tools"`
}

type toolFile struct {
	// ReadsOutside has to be written down. A tool where it was forgotten would
	// never mark the session.
	ReadsOutside *bool    `yaml:"reads_outside"`
	MailTo       []string `yaml:"mail_to"`
	Opens        []string `yaml:"opens"`
	Other        []string `yaml:"other"`
}

// LoadSettings reads the tools file. Anything unclear in it is an error.
func LoadSettings(data []byte) (Settings, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	var file settingsFile
	if err := decoder.Decode(&file); err != nil {
		return Settings{}, fmt.Errorf("read the tools file: %w", err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return Settings{}, errors.New("the tools file must be a single YAML document")
	}
	if file.Version != settingsVersion {
		return Settings{}, fmt.Errorf("the tools file needs version: %d", settingsVersion)
	}
	if len(file.Tools) == 0 {
		return Settings{}, errors.New("the tools file has no tools")
	}

	settings := Settings{trusted: map[string]bool{}, tools: map[string]tool{}}
	for _, text := range file.Trusted {
		one, err := parseRecipients(text)
		if err != nil || len(one) != 1 {
			return Settings{}, fmt.Errorf("trusted: %q is not one plain address", text)
		}
		settings.trusted[one[0]] = true
	}
	for name, raw := range file.Tools {
		checked, err := raw.check()
		if err != nil {
			return Settings{}, fmt.Errorf("tool %q: %w", name, err)
		}
		settings.tools[name] = checked
	}
	return settings, nil
}

func (raw toolFile) check() (tool, error) {
	if raw.ReadsOutside == nil {
		return tool{}, errors.New("reads_outside is missing")
	}
	checked := tool{readsOutside: *raw.ReadsOutside, fields: map[string]fieldKind{}}
	for _, group := range []struct {
		names []string
		kind  fieldKind
	}{{raw.MailTo, mailTo}, {raw.Opens, opens}, {raw.Other, harmless}} {
		for _, name := range group.names {
			if _, twice := checked.fields[name]; twice {
				return tool{}, fmt.Errorf("field %q is listed twice", name)
			}
			checked.fields[name] = group.kind
		}
	}
	return checked, nil
}

func (t tool) sends() bool {
	for _, kind := range t.fields {
		if kind != harmless {
			return true
		}
	}
	return false
}
