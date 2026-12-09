package main

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/metruzanca/sherpa/internal/kb"
)

func TestSplitList(t *testing.T) {
	got := splitList(" 123,456 789,, ")
	want := []string{"123", "456", "789"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("splitList = %v, want %v", got, want)
	}
}

func TestRefreshInterval(t *testing.T) {
	cases := []struct {
		hours int
		want  time.Duration
	}{
		{-1, 0},
		{0, 0},
		{6, 6 * time.Hour},
		{24, 24 * time.Hour},
	}
	for _, tc := range cases {
		if got := refreshInterval(tc.hours); got != tc.want {
			t.Fatalf("refreshInterval(%d) = %s, want %s", tc.hours, got, tc.want)
		}
	}
}

func TestMergeSeedsDedupesNormalizedTitles(t *testing.T) {
	got := mergeSeeds(
		[]string{"Condition_Overload_(Mechanic)", "Serration"},
		[]string{"condition overload (mechanic)", " Galvanized_Aptitude "},
	)
	want := []string{"Condition_Overload_(Mechanic)", "Serration", "Galvanized_Aptitude"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mergeSeeds = %#v, want %#v", got, want)
	}
}

func TestAnsweredEvalBlock(t *testing.T) {
	if message, blocked := answeredEvalBlock(10, false, 4); blocked || message != "" {
		t.Fatalf("small run blocked: %q", message)
	}
	message, blocked := answeredEvalBlock(183, false, 4)
	if !blocked {
		t.Fatal("full answered run was not blocked")
	}
	if !strings.Contains(message, "183") || !strings.Contains(message, "-full") {
		t.Fatalf("message = %q", message)
	}
	if _, blocked := answeredEvalBlock(183, true, 4); blocked {
		t.Fatal("confirmed full run was blocked")
	}
	if message, _ := answeredEvalBlock(183, false, 0); !strings.Contains(message, "1098") {
		t.Fatalf("expected the default round estimate, got %q", message)
	}
}

func TestDefaultEvalOutput(t *testing.T) {
	if got := defaultEvalOutput(false); got != "./eval/results.json" {
		t.Fatalf("auto report = %q", got)
	}
	if got := defaultEvalOutput(true); got != "./eval/results-answers.json" {
		t.Fatalf("answered report = %q", got)
	}
}

func TestFilterRatings(t *testing.T) {
	ratings := []kb.ResponseRating{
		{MessageID: "1", Vote: "down"},
		{MessageID: "2", Vote: "up"},
		{MessageID: "3", Vote: "down"},
	}
	if got := filterRatings(ratings, ""); len(got) != 3 {
		t.Fatalf("no filter kept %d ratings", len(got))
	}
	down := filterRatings(ratings, "DOWN")
	if len(down) != 2 || down[0].MessageID != "1" || down[1].MessageID != "3" {
		t.Fatalf("down filter = %#v", down)
	}
	if got := filterRatings(ratings, "up"); len(got) != 1 || got[0].MessageID != "2" {
		t.Fatalf("up filter = %#v", got)
	}
}
