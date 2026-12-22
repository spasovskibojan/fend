package score

import (
	"testing"

	"github.com/spasovskibojan/fend/internal/signals"
)

func TestJudge(t *testing.T) {
	thresholds := Thresholds{Review: 30, Block: 70}
	points := func(values ...int) []signals.Hit {
		var hits []signals.Hit
		for _, value := range values {
			hits = append(hits, signals.Hit{Points: value})
		}
		return hits
	}

	tests := []struct {
		name        string
		hits        []signals.Hit
		wantScore   int
		wantVerdict Verdict
	}{
		{"no findings", nil, 0, Allow},
		{"just below review", points(29), 29, Allow},
		{"at review", points(30), 30, Review},
		{"just below block", points(40, 29), 69, Review},
		{"at block", points(40, 30), 70, Block},
		{"capped", points(80, 40, 40), Max, Block},
		{"hard block without points", []signals.Hit{{HardBlock: true}}, 0, Block},
		{"hard block among others", []signals.Hit{{Points: 10}, {HardBlock: true}}, 10, Block},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			score, verdict := Judge(tt.hits, thresholds)

			if score != tt.wantScore || verdict != tt.wantVerdict {
				t.Errorf("got %d %s, want %d %s", score, verdict, tt.wantScore, tt.wantVerdict)
			}
		})
	}
}

func TestThresholdsValidate(t *testing.T) {
	tests := []struct {
		thresholds Thresholds
		wantValid  bool
	}{
		{Thresholds{30, 70}, true},
		{Thresholds{1, Max}, true},
		{Thresholds{0, 70}, false},
		{Thresholds{-5, 70}, false},
		{Thresholds{70, 70}, false},
		{Thresholds{80, 70}, false},
		{Thresholds{30, Max + 1}, false},
		{Thresholds{}, false},
	}

	for _, tt := range tests {
		if err := tt.thresholds.Validate(); (err == nil) != tt.wantValid {
			t.Errorf("Validate(%+v) = %v", tt.thresholds, err)
		}
	}
}
