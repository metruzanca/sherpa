package curated

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMythGuideStaysOutOfTheWikiSeed guards the joke. seed_from_guidance turns
// every related_pages entry into a wiki seed, and the live Keles page is a
// humorous redirect that says the weapon is not real.
func TestMythGuideStaysOutOfTheWikiSeed(t *testing.T) {
	path := filepath.Join("..", "..", "..", "curated", "warframe", "keles.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	body := string(data)
	if !strings.Contains(body, "fact_type: myth") {
		t.Error("keles.md must use fact_type: myth so only the myth lane can load it")
	}
	if strings.Contains(body, "related_pages") {
		t.Error("keles.md must not use related_pages: the live wiki page debunks the joke")
	}
}
