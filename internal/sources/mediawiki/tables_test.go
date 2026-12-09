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

func TestExtractTabTableListKeepsOrder(t *testing.T) {
	page := `<div class="mw-parser-output">
		<h2>Release Order</h2>
		<div class="tabber">
			<div class="tabbertab" data-title="All ">
				<table class="wikitable">
					<tr><th>Name</th><th>Date</th></tr>
					<tr><td>Ash</td><td>2012-10-25</td></tr>
				</table>
			</div>
			<div class="tabbertab" data-title="Prime ">
				<table class="wikitable">
					<tr><th>Name</th><th>Release Date</th><th>Vaulted Status</th></tr>
					<tr><td>Excalibur Prime</td><td>2013-01-29</td><td>Vaulted</td></tr>
					<tr><td>Frost Prime</td><td>2013-05-03</td><td>Vaulted</td></tr>
				</table>
			</div>
		</div>
	</div>`

	sections := ExtractSectionsWithOptions(page, ExtractOptions{TabTables: []string{"prime"}})
	if len(sections) != 1 {
		t.Fatalf("expected one section, got %d: %#v", len(sections), sections)
	}
	section := sections[0]
	if section.Heading != "Release Order > Prime" {
		t.Fatalf("unexpected heading %q", section.Heading)
	}
	for _, want := range []string{
		"1. Name: Excalibur Prime. Release Date: 2013-01-29. Vaulted Status: Vaulted.",
		"2. Name: Frost Prime. Release Date: 2013-05-03. Vaulted Status: Vaulted.",
	} {
		if !strings.Contains(section.Text, want) {
			t.Errorf("table list missing %q: %q", want, section.Text)
		}
	}
	if first, second := strings.Index(section.Text, "Excalibur Prime"), strings.Index(section.Text, "Frost Prime"); first >= second {
		t.Errorf("table list lost source order: %q", section.Text)
	}
	if strings.Contains(section.Text, "Ash") || strings.Contains(section.Text, "2012-10-25") {
		t.Errorf("unselected tab leaked into the table list: %q", section.Text)
	}
}

func TestExtractTabTableListAcceptsArticleTable(t *testing.T) {
	page := `<div class="tabber">
		<div class="tabbertab" data-title="Vaulted Items">
			<table class="article-table lighttable sortable">
				<tr><th>Item Name</th><th>Initial Vaulting<br /><div>(YYYY-MM-DD)</div></th></tr>
				<tr><td>Ash Prime</td><td>2017-05-30</td></tr>
			</table>
		</div>
	</div>`

	sections := ExtractSectionsWithOptions(page, ExtractOptions{TabTables: []string{"Vaulted Items"}})
	if len(sections) != 1 {
		t.Fatalf("expected one section, got %d: %#v", len(sections), sections)
	}
	want := "1. Item Name: Ash Prime. Initial Vaulting (YYYY-MM-DD): 2017-05-30."
	if !strings.Contains(sections[0].Text, want) {
		t.Fatalf("article-table row missing: %q", sections[0].Text)
	}
}

func TestExtractTabberSkippedWithoutConfig(t *testing.T) {
	page := `<div class="mw-parser-output">
		<h2>Release Order</h2>
		<div class="tabber">
			<div class="tabbertab" data-title="Prime">
				<table class="wikitable">
					<tr><th>Name</th><th>Release Date</th></tr>
					<tr><td>Excalibur Prime</td><td>2013-01-29</td></tr>
				</table>
			</div>
		</div>
	</div>`

	joined := strings.Join(sectionsText(ExtractSections(page)), "\n")
	if strings.Contains(joined, "Excalibur Prime") {
		t.Fatalf("tabber should be skipped without config: %q", joined)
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

func TestTabTablesMatchNormalizesTitle(t *testing.T) {
	client := &Client{TabTables: map[string][]string{
		"Prime_Vault": {"Vaulted Items", "Not Yet Vaulted"},
	}}
	if got := client.tabTables("Prime_Vault", "Prime Vault"); len(got) != 2 {
		t.Fatalf("expected tab table match, got %#v", got)
	}
	if got := client.tabTables("prime vault", ""); len(got) != 2 {
		t.Fatalf("expected case and underscore differences to match, got %#v", got)
	}
	if got := client.tabTables("Warframes", "Warframes"); got != nil {
		t.Fatalf("unlisted page should not use tab tables, got %#v", got)
	}
}

func TestExtractorVersionIncludesTabTables(t *testing.T) {
	client := &Client{TabTables: map[string][]string{
		"Warframes": {"Prime"},
	}}
	got := client.ExtractorVersion("Warframes")
	if !strings.Contains(got, "+tablist:") || !strings.Contains(got, "prime") {
		t.Fatalf("extractor version should include the selected tabs, got %q", got)
	}
	if plain := client.ExtractorVersion("Serration"); strings.Contains(plain, "+tablist:") {
		t.Fatalf("unlisted page should keep the plain version, got %q", plain)
	}
}

func sectionsText(sections []source.Section) []string {
	out := make([]string, 0, len(sections))
	for _, section := range sections {
		out = append(out, section.Text)
	}
	return out
}
