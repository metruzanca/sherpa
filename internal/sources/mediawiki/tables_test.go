package mediawiki

import (
	"strings"
	"testing"

	"github.com/metruzanca/sherpa/internal/source"
)

func TestExtractTableRecords(t *testing.T) {
	page := `<div class="mw-parser-output">
		<h2>Attack Catalog</h2>
		<h3>Primaries</h3>
		<p>Listing only discrepant attacks. Anything not listed should be assumed to be Additive with +100% bonus.</p>
		<table class="wikitable sortable">
			<tbody>
				<tr>
					<th>Weapon</th>
					<th>Attack Name<sup class="reference">[2]</sup></th>
					<th>Math/Behavior Type</th>
					<th>Notes</th>
				</tr>
				<tr><td>Acceltra</td><td>Normal Attack</td><td>Adding</td><td></td></tr>
				<tr><td>Aeolak</td><td>Normal Attack</td><td>Multiplying</td><td></td></tr>
				<tr><td>Aeolak</td><td>Alt-fire</td><td>Multiplying</td><td>Uses parent damage.</td></tr>
			</tbody>
		</table>
	</div>`

	sections := ExtractSectionsWithOptions(page, ExtractOptions{TablesAsRecords: true})
	byHeading := make(map[string]string)
	for _, section := range sections {
		byHeading[section.Heading] = section.Text
	}

	note, ok := byHeading["Attack Catalog > Primaries"]
	if !ok {
		t.Fatalf("missing table intro section: %#v", byHeading)
	}
	if !strings.Contains(note, "Anything not listed") {
		t.Errorf("table intro lost its caveat: %q", note)
	}

	acceltra, ok := byHeading["Attack Catalog > Primaries > Acceltra"]
	if !ok {
		t.Fatalf("missing Acceltra section: %#v", byHeading)
	}
	for _, want := range []string{
		"Weapon: Acceltra",
		"Attack Name: Normal Attack",
		"Math/Behavior Type: Adding",
		"Table note: Listing only discrepant attacks",
	} {
		if !strings.Contains(acceltra, want) {
			t.Errorf("Acceltra section missing %q: %q", want, acceltra)
		}
	}

	aeolak, ok := byHeading["Attack Catalog > Primaries > Aeolak"]
	if !ok {
		t.Fatalf("missing Aeolak section: %#v", byHeading)
	}
	if strings.Count(aeolak, "Weapon: Aeolak") != 2 {
		t.Errorf("expected both Aeolak attacks in one section: %q", aeolak)
	}
	for _, want := range []string{"Attack Name: Alt-fire", "Uses parent damage."} {
		if !strings.Contains(aeolak, want) {
			t.Errorf("Aeolak section missing %q: %q", want, aeolak)
		}
	}

	joined := strings.Join(sectionsText(sections), "\n")
	if strings.Contains(joined, "Weapon | Attack Name") {
		t.Errorf("table was flattened despite record mode: %q", joined)
	}
	if strings.Contains(joined, "[2]") {
		t.Errorf("citation marker leaked into table records: %q", joined)
	}
}

func TestExtractTableRecordsDefaultOff(t *testing.T) {
	page := `<h2>Stats</h2>
		<p>This paragraph is long enough to be kept by the extractor.</p>
		<table class="wikitable"><tr><th>Rank</th><th>Bonus</th></tr><tr><td>0</td><td>15%</td></tr></table>`

	sections := ExtractSections(page)
	joined := strings.Join(sectionsText(sections), "\n")
	if !strings.Contains(joined, "Rank | Bonus") {
		t.Fatalf("default extraction should keep the flat table: %q", joined)
	}
}

func TestTablePageMatchNormalizesTitle(t *testing.T) {
	client := &Client{TablePages: []string{"Condition_Overload_(Mechanic)"}}
	if !client.tablePage("Condition_Overload_(Mechanic)", "Condition Overload (Mechanic)") {
		t.Fatal("expected normalized page title to match")
	}
	if !client.tablePage("condition_overload_(mechanic)", "") {
		t.Fatal("expected case and underscore differences to match")
	}
	if client.tablePage("Serration", "Serration") {
		t.Fatal("unlisted page should not use table records")
	}
}

func sectionsText(sections []source.Section) []string {
	out := make([]string, 0, len(sections))
	for _, section := range sections {
		out = append(out, section.Text)
	}
	return out
}
