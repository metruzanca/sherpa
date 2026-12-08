package exemplar

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

func writeFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadAndBlock(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "definition.yaml", `intent: definition
reviewed_at: 2026-12-08
source: rating
why: names the subject and stops
pairs:
  - question: What does Serration do?
    answer: Serration is the rifle base damage mod.
`)
	set, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if set.Len() != 1 {
		t.Fatalf("Len = %d, want 1", set.Len())
	}
	block := set.Block("What does Serration do?")
	if !strings.Contains(block, `<exemplars intent="definition">`) {
		t.Fatalf("block missing header: %q", block)
	}
	if !strings.Contains(block, "Serration is the rifle base damage mod.") {
		t.Fatalf("block missing answer: %q", block)
	}
	if !strings.Contains(block, "reuse a name, number, or fact") {
		t.Fatalf("block missing no-leak rule: %q", block)
	}
	if block := set.Block("How much is Soma Prime worth?"); block != "" {
		t.Fatalf("unmatched intent rendered %q, want empty", block)
	}
}

func TestLoadMissingDirIsEmpty(t *testing.T) {
	set, err := Load(filepath.Join(t.TempDir(), "absent"))
	if err != nil {
		t.Fatal(err)
	}
	if set.Len() != 0 {
		t.Fatalf("Len = %d, want 0", set.Len())
	}
	if set.Block("What does Serration do?") != "" {
		t.Fatal("missing directory still rendered a block")
	}
}

func TestLoadRejectsBadFiles(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"unknown intent", "intent: vibes\npairs:\n  - question: q\n    answer: a\n"},
		{"no pairs", "intent: definition\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, dir, "x.yaml", test.body)
			if _, err := Load(dir); err == nil {
				t.Fatal("Load accepted a bad exemplar file")
			}
		})
	}
}

func TestLoadRejectsDuplicateIntent(t *testing.T) {
	dir := t.TempDir()
	body := "intent: definition\npairs:\n  - question: q\n    answer: a\n"
	writeFile(t, dir, "a.yaml", body)
	writeFile(t, dir, "b.yaml", body)
	if _, err := Load(dir); err == nil {
		t.Fatal("Load accepted a duplicate intent")
	}
}

// TestCuratedExemplars checks the shipped exemplar files, which the running
// bot loads from the same place. A bad exemplar is a prompt bug, so it fails
// the build.
func TestCuratedExemplars(t *testing.T) {
	dir := "../../curated/exemplars/warframe"
	set, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if set.Len() == 0 {
		t.Fatal("no exemplars found")
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		file := File{}
		if err := yaml.Unmarshal(data, &file); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if len(file.Pairs) > 3 {
			t.Errorf("%s has %d pairs, over the 3 exemplar cap", path, len(file.Pairs))
		}
		if strings.TrimSpace(file.Why) == "" {
			t.Errorf("%s has no why field, so nobody knows what it teaches", path)
		}
		if file.Source != "rating" && file.Source != "best-of-n" && file.Source != "human" {
			t.Errorf("%s source %q is not rating, best-of-n, or human", path, file.Source)
		}
		if _, err := time.Parse("2006-01-02", file.ReviewedAt); err != nil {
			t.Errorf("%s reviewed_at %q is not a date", path, file.ReviewedAt)
		}
		seen := map[string]bool{}
		for _, pair := range file.Pairs {
			if strings.TrimSpace(pair.Question) == "" || strings.TrimSpace(pair.Answer) == "" {
				t.Errorf("%s has an empty question or answer", path)
			}
			if seen[pair.Question] {
				t.Errorf("%s repeats the question %q", path, pair.Question)
			}
			seen[pair.Question] = true
			if n := utf8.RuneCountInString(pair.Answer); n > 400 {
				t.Errorf("%s answer for %q is %d runes, over the 400 style target", path, pair.Question, n)
			}
			if strings.Contains(pair.Answer, "\u2014") {
				t.Errorf("%s answer for %q has an em dash", path, pair.Question)
			}
			if strings.Contains(pair.Answer, "http") && !strings.Contains(pair.Answer, "https://wiki.warframe.com") {
				t.Errorf("%s answer for %q links something other than the live wiki", path, pair.Question)
			}
		}
	}
}
