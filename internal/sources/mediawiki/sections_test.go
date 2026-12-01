package mediawiki

import (
	"strings"
	"testing"
)

func TestExtractSections(t *testing.T) {
	page := `<div class="mw-parser-output">
		<p>Serration is a rifle mod that increases base damage. It is one of the first mods most players max.</p>
		<div class="infobox">This infobox text must not appear.</div>
		<h2><span>Stats</span></h2>
		<p>Serration adds bonus base damage at every rank. The bonus is additive with other base damage mods.</p>
		<table><tr><th>Rank</th><th>Bonus</th></tr><tr><td>0</td><td>15%</td></tr></table>
		<h3>Drop</h3>
		<p>Serration drops from several early enemies and can be traded between players.</p>
		<div class="navbox">This navbox text must not appear.</div>
		<h2>Patch History</h2>
		<p>Serration has been changed by several updates over the years.</p>
		<script>this script must not appear</script>
	</div>`

	sections := ExtractSections(page)
	if len(sections) < 4 {
		t.Fatalf("expected at least 4 sections, got %d: %#v", len(sections), sections)
	}

	byHeading := make(map[string]string)
	for _, section := range sections {
		byHeading[section.Heading] = section.Text
	}

	if !strings.Contains(byHeading["Overview"], "rifle mod") {
		t.Errorf("Overview missing intro text: %q", byHeading["Overview"])
	}
	if !strings.Contains(byHeading["Stats"], "additive") {
		t.Errorf("Stats missing text: %q", byHeading["Stats"])
	}
	if !strings.Contains(byHeading["Stats"], "Rank | Bonus") {
		t.Errorf("Stats missing table text: %q", byHeading["Stats"])
	}
	if !strings.Contains(byHeading["Stats > Drop"], "early enemies") {
		t.Errorf("Drop section missing text: %q", byHeading["Stats > Drop"])
	}
	if !strings.Contains(byHeading["Patch History"], "several updates") {
		t.Errorf("Patch History missing text: %q", byHeading["Patch History"])
	}

	joined := strings.Join([]string{
		byHeading["Overview"], byHeading["Stats"], byHeading["Stats > Drop"], byHeading["Patch History"],
	}, "\n")
	for _, unwanted := range []string{"infobox text", "navbox text", "script must not appear"} {
		if strings.Contains(joined, unwanted) {
			t.Errorf("extracted text contains %q", unwanted)
		}
	}
}

func TestExtractSectionsDropsEmptySections(t *testing.T) {
	page := `<h2>Empty</h2><h2>Short</h2><p>too short</p><h2>Useful</h2><p>` +
		strings.Repeat("This section has enough text to be kept by the extractor. ", 2) + `</p>`
	sections := ExtractSections(page)
	if len(sections) != 1 {
		t.Fatalf("expected one useful section, got %d: %#v", len(sections), sections)
	}
	if sections[0].Heading != "Useful" {
		t.Fatalf("unexpected heading %q", sections[0].Heading)
	}
}
