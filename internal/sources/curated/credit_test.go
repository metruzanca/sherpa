package curated

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// TestBuildGuidesHaveCredit enforces the rule that a tested loadout says who
// made it. The credit is what lets the bot answer "who made this build".
func TestBuildGuidesHaveCredit(t *testing.T) {
	root := filepath.Join("..", "..", "..", "curated", "warframe")
	client := New(root)
	ctx := context.Background()
	refs, err := client.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	builds := 0
	for _, ref := range refs {
		doc, err := client.Fetch(ctx, ref)
		if err != nil {
			t.Fatalf("%s: %v", ref, err)
		}
		if !doc.Build {
			continue
		}
		builds++
		if strings.TrimSpace(doc.Credit) == "" {
			t.Errorf("%s sets build: true but has no credit", ref)
		}
		if strings.Contains(strings.ToLower(doc.Credit), "http") {
			t.Errorf("%s credit contains a link, credits are names only: %q", ref, doc.Credit)
		}
	}
	if builds == 0 {
		t.Fatal("no build guides found")
	}
}
