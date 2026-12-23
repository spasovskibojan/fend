package main

import (
	"bufio"
	"bytes"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"unicode/utf8"

	"github.com/spasovskibojan/fend/internal/scan"
)

// maxLineBytes leaves room for the largest text written entirely as \uXXXX
// escapes.
const maxLineBytes = 8 * scan.MaxInputBytes

var utf8BOM = []byte("\uFEFF")

var errEmpty = errors.New("the input is empty: nothing was scanned")

// open returns the named file, or standard input for "-".
func open(path string, stdin io.Reader) (io.ReadCloser, error) {
	if path == "-" {
		return io.NopCloser(stdin), nil
	}
	return os.Open(path)
}

// readDocument returns the text of one file or of standard input.
func readDocument(path string, stdin io.Reader) (string, error) {
	source, err := open(path, stdin)
	if err != nil {
		return "", err
	}
	defer source.Close()

	// One byte more than allowed is enough to know the input is too large.
	data, err := io.ReadAll(io.LimitReader(source, scan.MaxInputBytes+1))
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	if len(data) > scan.MaxInputBytes {
		return "", scan.ErrTooLarge
	}
	if err := checkText(data); err != nil {
		return "", err
	}
	return string(data), nil
}

// checkText refuses a file that fend would misread. Compressed or differently
// encoded files show no words in their bytes and would be reported as clean.
func checkText(data []byte) error {
	content := bytes.TrimSpace(bytes.TrimPrefix(data, utf8BOM))
	switch {
	case len(content) == 0:
		return errEmpty
	// A PDF can be plain ASCII, and its text is still not readable as it is.
	case bytes.HasPrefix(content, []byte("%PDF-")):
		return errors.New("this looks like a PDF: fend scans plain text only")
	case bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data):
		return errors.New("this is not UTF-8 text, so it was not scanned " +
			"(Windows PowerShell writes UTF-16 unless you add -Encoding utf8)")
	}
	return nil
}

// record is one line of JSONL input.
type record struct {
	ID   jsontext.Value `json:"id"`
	Text *string        `json:"text"`
}

// readRecords calls handle for every line. A line that can't be understood ends
// the run: skipping it would leave a text unscanned without anyone noticing.
//
// It reads with encoding/json/v2, which refuses a repeated key and broken UTF-8
// and matches "text" exactly. The older package would let {"text": attack,
// "Text": "hi"} scan only "hi".
func readRecords(source io.Reader, handle func(record) error) error {
	lines := bufio.NewScanner(source)
	lines.Buffer(nil, maxLineBytes)

	number, records := 0, 0
	for lines.Scan() {
		number++
		line := lines.Bytes()
		if number == 1 {
			line = bytes.TrimPrefix(line, utf8BOM)
		}
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}

		var next record
		if err := jsonv2.Unmarshal(line, &next); err != nil {
			return fmt.Errorf("line %d: %w", number, err)
		}
		if next.Text == nil {
			return fmt.Errorf(`line %d: no "text" field`, number)
		}
		if err := handle(next); err != nil {
			return err
		}
		records++
	}

	if errors.Is(lines.Err(), bufio.ErrTooLong) {
		return fmt.Errorf("line %d: longer than %d bytes", number+1, maxLineBytes)
	}
	if lines.Err() == nil && records == 0 {
		return errors.New("no records: nothing was scanned")
	}
	return lines.Err()
}
