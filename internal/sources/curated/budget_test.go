package curated

import (
	"context"
	"fmt"
	"testing"

	"github.com/metruzanca/sherpa/internal/ingest"
)

// guidanceMaxChars mirrors the default in retrieve.Config.GuidanceMaxChars.
// Guidance over this budget is trimmed to an outline plus the matched section,
// so a guide that fits whole reaches the model whole. Guides should stay under
// it on purpose, not by luck.
const guidanceMaxChars = 5000

// TestGuidesFitGuidanceBudget fails when a guide grows past the whole-guide
// budget. It measures the same thing the retriever measures: the rune total of
// every chunk, including the "Title > Heading" prefix added to each one.
func TestGuidesFitGuidanceBudget(t *testing.T) {
	client := New("../../../curated/warframe")
	ctx := context.Background()
	refs, err := client.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) == 0 {
		t.Fatal("no curated guides found")
	}
	for _, ref := range refs {
		doc, err := client.Fetch(ctx, ref)
		if err != nil {
			t.Fatalf("%s: %v", ref, err)
		}
		total := 0
		for _, chunk := range ingest.ChunkSections(doc.Title, doc.Sections, 2200) {
			total += len([]rune(chunk.Text)) + 2
		}
		if total > guidanceMaxChars {
			t.Errorf(
				"%s is %d runes of guidance, over the %d budget, so the bot would only see an outline. Split it into two guides named for their topic.",
				ref, total, guidanceMaxChars)
		}
		t.Logf("%-30s %4d / %d runes", ref, total, guidanceMaxChars)
	}
}

// TestGuidesHaveUsableSections catches a guide that parses but produces no
// retrievable chunks, or a section short enough to be dropped by the chunker.
func TestGuidesHaveUsableSections(t *testing.T) {
	client := New("../../../curated/warframe")
	ctx := context.Background()
	refs, err := client.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range refs {
		doc, err := client.Fetch(ctx, ref)
		if err != nil {
			t.Fatalf("%s: %v", ref, err)
		}
		chunks := ingest.ChunkSections(doc.Title, doc.Sections, 2200)
		if len(chunks) == 0 {
			t.Errorf("%s produced no chunks", ref)
			continue
		}
		for _, chunk := range chunks {
			if len([]rune(chunk.Text)) < 40 {
				t.Errorf("%s has a chunk under the 40 rune floor: %q", ref, chunk.Heading)
			}
		}
		for _, section := range doc.Sections {
			if section.Heading == "" {
				t.Errorf("%s has a section with no heading, so it is unreachable by heading", ref)
			}
		}
		if doc.Title == "" || doc.Title == fmt.Sprint(ref) {
			t.Errorf("%s has no title frontmatter", ref)
		}
	}
}
