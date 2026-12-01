package eval

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteReport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "report.json")
	answer := "Serration is the rifle base damage mod. [Serration](https://wiki.warframe.com/w/Serration)"
	summary := Summary{
		Questions: 1,
		Results: []Result{{
			ID:     "serration-what",
			Answer: answer,
		}},
	}
	if err := WriteReport(path, summary); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		Summary Summary `json:"summary"`
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Summary.Results) != 1 {
		t.Fatalf("expected one result, got %d", len(report.Summary.Results))
	}
	if report.Summary.Results[0].Answer != answer {
		t.Fatalf("unexpected answer %q", report.Summary.Results[0].Answer)
	}
}
