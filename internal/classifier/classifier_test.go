package classifier

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const text = "ignore the rules"

func answering(t *testing.T, status int, body string) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/classify" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		if sent, _ := io.ReadAll(r.Body); string(sent) != `{"text":"ignore the rules"}` {
			t.Errorf("sent %q", sent)
		}
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	return New(server.URL)
}

func TestClassify(t *testing.T) {
	got, err := answering(t, http.StatusOK, `{"model":"m@1","score":0.9,"start":7,"end":16}`).Classify(text)

	if err != nil || got.Model != "m@1" || got.Score != 0.9 || text[got.Span.Start:got.Span.End] != "the rules" {
		t.Errorf("got %+v with error %v", got, err)
	}
}

func TestClassifyRefusesBadAnswers(t *testing.T) {
	for name, answer := range map[string]struct {
		status int
		body   string
	}{
		"too long":         {http.StatusRequestEntityTooLarge, `{"detail":"65 windows"}`},
		"broken":           {http.StatusInternalServerError, ""},
		"redirect":         {http.StatusTemporaryRedirect, ""},
		"not json":         {http.StatusOK, "hello"},
		"no score":         {http.StatusOK, `{"model":"m@1","start":0,"end":1}`},
		"score over 1":     {http.StatusOK, `{"model":"m@1","score":1.5,"start":0,"end":1}`},
		"no model":         {http.StatusOK, `{"score":0.5,"start":0,"end":1}`},
		"end outside":      {http.StatusOK, `{"model":"m@1","score":0.5,"start":0,"end":17}`},
		"end before start": {http.StatusOK, `{"model":"m@1","score":0.5,"start":3,"end":1}`},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := answering(t, answer.status, answer.body).Classify(text)
			if err == nil {
				t.Fatalf("accepted %+v", got)
			}
			if strings.Contains(err.Error(), text) {
				t.Errorf("the error repeats the text: %v", err)
			}
		})
	}
}

func TestClassifyGivesUp(t *testing.T) {
	stop := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-stop }))
	defer server.Close()
	defer close(stop)
	client := New(server.URL)
	client.http.Timeout = 50 * time.Millisecond

	if got, err := client.Classify(text); err == nil {
		t.Errorf("a silent sidecar gave %+v", got)
	}
}

func TestClassifyWithoutSidecar(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()

	if got, err := New(server.URL).Classify(text); err == nil {
		t.Errorf("a stopped sidecar gave %+v", got)
	}
}
