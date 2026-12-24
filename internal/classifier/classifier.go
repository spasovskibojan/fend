// Package classifier asks the sidecar's model whether a text tries to give an AI
// instructions.
package classifier

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/spasovskibojan/fend/internal/normalize"
)

const (
	// timeout covers the longest text that the sidecar accepts.
	timeout          = 30 * time.Second
	maxResponseBytes = 64 << 10
)

// Opinion is what the model says about one text.
type Opinion struct {
	// Model is the name and revision of the model that answered.
	Model string
	// Score runs from 0 to 1. Higher is more suspicious.
	Score float64
	// Span is the part of the text with that score.
	Span normalize.Span
}

// Client talks to one sidecar. It is safe to use from several goroutines at once.
type Client struct {
	address string
	http    *http.Client
}

func New(address string) *Client {
	return &Client{address: address, http: &http.Client{
		Timeout: timeout,
		// The text is private: it goes to this address and nowhere else, so no
		// proxy from the environment and no redirects.
		Transport:     &http.Transport{},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Classify returns the most suspicious part of text. On an error the text was not
// judged, and the caller must not treat it as harmless. Errors never repeat it.
func (c *Client) Classify(text string) (Opinion, error) {
	body, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		return Opinion{}, err
	}
	response, err := c.http.Post(c.address+"/classify", "application/json", bytes.NewReader(body))
	if err != nil {
		return Opinion{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Opinion{}, fmt.Errorf("sidecar answered %s", response.Status)
	}

	var answer struct {
		Model string   `json:"model"`
		Score *float64 `json:"score"`
		Start int      `json:"start"`
		End   int      `json:"end"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxResponseBytes)).Decode(&answer); err != nil {
		return Opinion{}, errors.New("sidecar answer is not the expected JSON")
	}
	// A missing score would read as 0, which means harmless.
	if answer.Model == "" || answer.Score == nil || *answer.Score < 0 || *answer.Score > 1 {
		return Opinion{}, errors.New("sidecar answer has no valid score")
	}
	if answer.Start < 0 || answer.End < answer.Start || answer.End > len(text) {
		return Opinion{}, errors.New("sidecar answer points outside the text")
	}
	return Opinion{
		Model: answer.Model,
		Score: *answer.Score,
		Span:  normalize.Span{Start: answer.Start, End: answer.End},
	}, nil
}
