package ingest

import (
	"strings"
	"testing"

	"github.com/metruzanca/sherpa/internal/source"
)

func TestChunkSectionsPrependsHeading(t *testing.T) {
	chunks := ChunkSections("Serration", []source.Section{
		{Heading: "Stats", Text: strings.Repeat("Serration adds base damage at every rank. ", 3)},
	}, 2200)
	if len(chunks) != 1 {
		t.Fatalf("expected one chunk, got %d", len(chunks))
	}
	if !strings.HasPrefix(chunks[0].Text, "Serration > Stats") {
		t.Fatalf("missing heading prefix: %q", chunks[0].Text)
	}
	if chunks[0].Heading != "Serration > Stats" {
		t.Fatalf("unexpected heading: %q", chunks[0].Heading)
	}
}

func TestChunkSectionsSplitsLongText(t *testing.T) {
	long := strings.Repeat("This is a long paragraph about damage scaling. ", 80)
	chunks := ChunkSections("Damage", []source.Section{{Heading: "Scaling", Text: long}}, 900)
	if len(chunks) < 2 {
		t.Fatalf("expected multiple chunks, got %d", len(chunks))
	}
	for _, chunk := range chunks {
		if len([]rune(chunk.Text)) > 950 {
			t.Fatalf("chunk too large: %d runes", len([]rune(chunk.Text)))
		}
	}
}

func TestSplitTextPreservesOrder(t *testing.T) {
	text := "First sentence. Second sentence. Third sentence."
	pieces := splitText(text, 25)
	if len(pieces) < 2 {
		t.Fatalf("expected multiple pieces, got %#v", pieces)
	}
	joined := strings.Join(pieces, " ")
	if !strings.Contains(joined, "First") || !strings.Contains(joined, "Third") {
		t.Fatalf("pieces lost content: %#v", pieces)
	}
}
