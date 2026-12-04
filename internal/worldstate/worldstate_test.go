package worldstate

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const catalogFixture = `
-- A trimmed copy of Module:Vendors/data.
return {
	Vendors = {
		Eleanor = {
			Currency = "Standing",
			Link = "Eleanor",
			Name = "Eleanor",
			Offerings = {
				{ "Primary Crux", "Arcane", 7500, 1, Prereq = 2 },
				{ "Elemental Vice", "Item", 50000, 1, Prereq = 5 },
				{ "Coda Hema", "Weapon", { ["Live Heartcell"] = 10 }, 1, Prereq = 0 },
				-- Capturas' currencies change everyday
				{ "Albrecht's Bureau Scene", "Captura", 25000, 1, Prereq = 5 },
			},
			Ranks = { [0] = "Neutral", "Leftovers", "Fresh Slice", "2-For-1", "Hot & Fresh", "Pizza Party" },
			Type = "Store",
		},
		["Acrithis"] = {
			Currency = "Pathos Clamp",
			Link = "Acrithis#Wares",
			Name = "Acrithis",
			Offerings = {
				{ "Orokin Reactor", "Item", 20, 1, Timer = 604800 },
				{ "Arcane Intention", "Arcane", 10, 1, Timer = 86400 },
			},
			Type = "Store",
		},
		["Operational Supply"] = {
			Currency = { "Standing", "Credits" },
			Link = "Operational Supply",
			Name = "Operational Supply",
			Offerings = {
				{
					"Fosfor Blau (x20) Blueprint",
					"Blueprint",
					{ Credits = 500, Standing = 250 },
					1,
					Prereq = 0
				},
			},
			Ranks = { [0] = "Neutral" },
			Type = "Syndicate",
		},
		Event = {
			Currency = "Standing",
			Link = "Event",
			Name = "Event",
			Offerings = {
				{ "Event Mod", "Mod", 75 },
			},
			Type = "Event",
		},
		Market = {
			Currency = "Credits",
			Link = "Market",
			Name = "In-Game Market",
			Offerings = {
				{ "Orokin Catalyst Blueprint", "Blueprint", 50000 },
			},
			Type = "Store",
		},
		["Varzia"] = {
			Currency = "Aya",
			Link = "Varzia",
			Name = "Varzia",
			Offerings = {
				{ "Sevagoth Prime", "Warframe", 3 },
			},
			Type = "Store",
		},
	},
}
`

func loadFixtureCatalog(t *testing.T) *Catalog {
	t.Helper()
	value, err := parseLuaTable(catalogFixture)
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := decodeCatalog(value, "1", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return catalog
}

func TestParseLuaTableRejectsCode(t *testing.T) {
	for _, source := range []string{
		`return { print("hi") }`,
		`return { Vendors = os.time() }`,
		`return { "unterminated }`,
	} {
		if _, err := parseLuaTable(source); err == nil {
			t.Fatalf("expected an error for %q", source)
		}
	}
}

func TestDecodeCatalog(t *testing.T) {
	catalog := loadFixtureCatalog(t)
	if len(catalog.Vendors) != 6 {
		t.Fatalf("expected six vendors, got %d", len(catalog.Vendors))
	}

	eleanor, candidates := catalog.Lookup("eleanor")
	if eleanor == nil {
		t.Fatalf("missing Eleanor, candidates %v", candidates)
	}
	if eleanor.Currency[0] != "Standing" {
		t.Fatalf("unexpected currency %v", eleanor.Currency)
	}
	if got := eleanor.Ranks["2"]; got != "Fresh Slice" {
		t.Fatalf("unexpected rank 2 %q", got)
	}
	if got := eleanor.Ranks["5"]; got != "Pizza Party" {
		t.Fatalf("unexpected rank 5 %q", got)
	}

	vice, _ := eleanor.FindOffering("Elemental Vice")
	if len(vice) != 1 {
		t.Fatalf("missing Elemental Vice: %#v", vice)
	}
	if vice[0].Cost[0].Currency != "Standing" || vice[0].Cost[0].Amount != 50000 {
		t.Fatalf("unexpected Elemental Vice cost %#v", vice[0].Cost)
	}
	if vice[0].RankName != "Pizza Party" {
		t.Fatalf("unexpected rank name %q", vice[0].RankName)
	}

	coda, _ := eleanor.FindOffering("Coda Hema")
	if len(coda) != 1 || len(coda[0].Cost) != 1 {
		t.Fatalf("unexpected Coda Hema %#v", coda)
	}
	if coda[0].Cost[0].Currency != "Live Heartcell" || coda[0].Cost[0].Amount != 10 {
		t.Fatalf("unexpected Coda cost %#v", coda[0].Cost)
	}

	operational, _ := catalog.Lookup("Operational Supply")
	if operational == nil {
		t.Fatal("missing Operational Supply")
	}
	cost := operational.Offerings[0].Cost
	if len(cost) != 2 || cost[0].Currency != "Credits" || cost[1].Currency != "Standing" {
		t.Fatalf("unexpected multi-currency cost %#v", cost)
	}
	if cost[0].Amount != 500 || cost[1].Amount != 250 {
		t.Fatalf("unexpected multi-currency amounts %#v", cost)
	}
}

func TestCatalogAliasesAndAmbiguity(t *testing.T) {
	catalog := loadFixtureCatalog(t)
	if vendor, _ := catalog.Lookup("market"); vendor == nil {
		t.Fatal("market alias should resolve when the catalog has In-Game Market")
	}
	if vendor, _ := catalog.Lookup("simaris"); vendor != nil {
		t.Fatal("simaris is not in the fixture")
	}
	if _, candidates := catalog.Lookup("unknown"); len(candidates) != 6 {
		t.Fatalf("expected six candidates, got %v", candidates)
	}
}

func TestFindOfferingCandidates(t *testing.T) {
	catalog := loadFixtureCatalog(t)
	eleanor, _ := catalog.Lookup("Eleanor")
	offerings, candidates := eleanor.FindOffering("nope")
	if len(offerings) != 0 {
		t.Fatalf("unexpected offerings %#v", offerings)
	}
	if len(candidates) == 0 {
		t.Fatal("expected item candidates")
	}
}

func TestRotationFor(t *testing.T) {
	catalog := loadFixtureCatalog(t)
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

	acrithis, _ := catalog.Lookup("Acrithis")
	rotation := rotationFor(acrithis, now)
	if rotation == nil {
		t.Fatal("Acrithis should have a rotation")
	}
	if rotation.DailyReset != "2026-12-05T00:00:00Z" {
		t.Fatalf("unexpected daily reset %q", rotation.DailyReset)
	}
	if rotation.WeeklyReset != "2026-12-07T00:00:00Z" {
		t.Fatalf("unexpected weekly reset %q", rotation.WeeklyReset)
	}
	if !strings.Contains(rotation.Note, "five weekly") {
		t.Fatalf("unexpected note %q", rotation.Note)
	}

	eleanor, _ := catalog.Lookup("Eleanor")
	rotation = rotationFor(eleanor, now)
	if rotation == nil || rotation.Kind != "batch" {
		t.Fatalf("Eleanor should have a batch rotation: %#v", rotation)
	}
	if rotation.NextChange != "2026-12-06T00:00:00Z" {
		t.Fatalf("unexpected batch change %q", rotation.NextChange)
	}
}

func TestNextResetTimes(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	if got := nextDailyReset(now).Format(time.RFC3339); got != "2026-12-05T00:00:00Z" {
		t.Fatalf("unexpected daily reset %q", got)
	}
	if got := nextWeeklyReset(now).Format(time.RFC3339); got != "2026-12-07T00:00:00Z" {
		t.Fatalf("unexpected weekly reset %q", got)
	}
	if got := nextBatchChange(now).Format(time.RFC3339); got != "2026-12-06T00:00:00Z" {
		t.Fatalf("unexpected batch change %q", got)
	}
}

func TestWikiURL(t *testing.T) {
	cases := map[string]string{
		"Eleanor":            "https://wiki.warframe.com/w/Eleanor",
		"Acrithis#Wares":     "https://wiki.warframe.com/w/Acrithis#Wares",
		"Kullervo's Archive": "https://wiki.warframe.com/w/Kullervo%27s_Archive",
	}
	for link, want := range cases {
		if got := wikiURL("https://wiki.warframe.com", link); got != want {
			t.Errorf("wikiURL(%q) = %q, want %q", link, got, want)
		}
	}
}

func TestCatalogClientCachesAndFallsBack(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	calls := 0
	fail := false
	client := NewCatalogClient(func(ctx context.Context, title string) (string, string, error) {
		calls++
		if fail {
			return "", "", errors.New("wiki down")
		}
		return catalogFixture, "1", nil
	}, time.Hour)
	client.MaxStale = 24 * time.Hour

	if _, stale, err := client.Get(context.Background(), now); err != nil || stale {
		t.Fatalf("unexpected first fetch: stale=%t err=%v", stale, err)
	}
	if _, _, err := client.Get(context.Background(), now.Add(30*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("expected one fetch, got %d", calls)
	}

	fail = true
	if _, stale, err := client.Get(context.Background(), now.Add(2*time.Hour)); err != nil || !stale {
		t.Fatalf("expected a stale catalog, stale=%t err=%v", stale, err)
	}
	if _, _, err := client.Get(context.Background(), now.Add(48*time.Hour)); err == nil {
		t.Fatal("expected an error after the stale window")
	}
}
