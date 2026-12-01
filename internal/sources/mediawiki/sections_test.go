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

func TestExtractInfoboxStats(t *testing.T) {
	page := `<div class="mw-parser-output">
		<div class="infobox tabber-borderless">
			<div class="title">Critical Deceleration</div>
			<div class="group">
				<div class="header">Max Rank Description</div>
				<div class="row"><div class="value caption">+200% Critical Chance<br />-20% Fire Rate</div></div>
			</div>
			<div class="group">
				<div class="header">General Information</div>
				<div class="row"><div class="label left">Type</div><div class="value right">Shotgun</div></div>
				<div class="row"><div class="label left">Rarity</div><div class="value right">Rare</div></div>
				<div class="row"><div class="label left">Incompatible Mods</div><div class="value right"><span class="tooltip" data-param-name="Blunderbuss"></span></div></div>
				<div class="row"><div class="label left">Max Rank</div><div class="value right">5</div></div>
			</div>
		</div>
		<p>Critical Deceleration is a shotgun mod that increases critical chance but reduces fire rate.</p>
	</div>`

	sections := ExtractSections(page)
	byHeading := make(map[string]string)
	for _, section := range sections {
		byHeading[section.Heading] = section.Text
	}
	overview := byHeading["Overview"]
	for _, want := range []string{
		"Critical Deceleration is a shotgun mod",
		"Key stats:",
		"Max Rank Description:",
		"+200% Critical Chance -20% Fire Rate",
		"Type: Shotgun",
		"Rarity: Rare",
		"Incompatible Mods: Blunderbuss",
		"Max Rank: 5",
	} {
		if !strings.Contains(overview, want) {
			t.Errorf("Overview missing %q: %q", want, overview)
		}
	}
	if _, ok := byHeading["Stats"]; ok {
		t.Errorf("infobox should merge into Overview, not a separate Stats section")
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
