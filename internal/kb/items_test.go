package kb

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestItemNames(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "names.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	records := []ItemRecord{
		{ID: "serration", Name: "Serration", Category: "Mods"},
		{ID: "serration2", Name: "Serration", Category: "Mods"},
		{ID: "burston", Name: "Burston Prime", Category: "Primary"},
	}
	if err := store.ReplaceItems(ctx, "test", 1, records, "now"); err != nil {
		t.Fatal(err)
	}

	names, err := store.ItemNames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 {
		t.Fatalf("expected two distinct names, got %#v", names)
	}
	seen := make(map[string]string, len(names))
	for _, name := range names {
		seen[name.Name] = name.Category
	}
	if seen["Serration"] != "Mods" || seen["Burston Prime"] != "Primary" {
		t.Fatalf("unexpected item names: %#v", names)
	}
}

func TestQueryItems(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "items.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	records := []ItemRecord{
		{
			ID: "soma", Name: "Soma Prime", Category: "Primary", ItemType: "Rifle",
			WikiURL:  "https://wiki.warframe.com/w/Soma/Prime",
			ImageURL: "https://wiki.warframe.com/images/SomaPrime.png",
			Stats: []ItemStat{
				{Key: "crit_multiplier", Value: 3, Unit: "x"},
				{Key: "crit_chance", Value: 30, Unit: "%"},
				{Form: "Incarnon Form", Key: "crit_multiplier", Value: 3.4, Unit: "x"},
			},
		},
		{
			ID: "vinquibus", Name: "Vinquibus", Category: "Primary", ItemType: "Rifle",
			Stats: []ItemStat{{Key: "crit_multiplier", Value: 3.2, Unit: "x"}},
		},
		{
			ID: "valkyr", Name: "Valkyr Prime", Category: "Warframes", ItemType: "Warframe",
			Stats: []ItemStat{{Key: "armor", Value: 1000}},
		},
	}
	if err := store.ReplaceItems(ctx, "test-1", 1, records, "now"); err != nil {
		t.Fatal(err)
	}
	version, err := store.ItemSyncVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if version != "test-1" {
		t.Fatalf("unexpected sync version %q", version)
	}
	dataVersion, err := store.ItemSyncDataVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if dataVersion != 1 {
		t.Fatalf("unexpected sync data version %d", dataVersion)
	}

	items, err := store.QueryItems(ctx, ItemQuery{
		Category: "Primary",
		Filters:  []ItemFilter{{Stat: "crit_multiplier", Op: ">=", Value: 3}},
		SortBy:   "crit_multiplier",
		Order:    "desc",
		Limit:    10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Name != "Vinquibus" || items[1].Name != "Soma Prime" {
		t.Fatalf("unexpected sorted items: %#v", items)
	}
	if items[0].Stats["crit_multiplier"] != 3.2 {
		t.Fatalf("unexpected Vinquibus crit multiplier: %#v", items[0].Stats)
	}
	if items[1].ImageURL != "https://wiki.warframe.com/images/SomaPrime.png" {
		t.Fatalf("unexpected Soma image %q", items[1].ImageURL)
	}

	count, err := store.CountItems(ctx, ItemQuery{
		Category: "Primary",
		Filters:  []ItemFilter{{Stat: "crit_multiplier", Op: ">=", Value: 3}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("unexpected item count %d", count)
	}

	items, err = store.QueryItems(ctx, ItemQuery{Name: "Soma Prime", Form: "Incarnon Form"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Stats["crit_multiplier"] != 3.4 {
		t.Fatalf("unexpected Incarnon lookup: %#v", items)
	}

	// The model writes form names from the payload, so case must not matter.
	items, err = store.QueryItems(ctx, ItemQuery{Name: "Soma Prime", Form: "incarnon form"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Stats["crit_multiplier"] != 3.4 {
		t.Fatalf("case-insensitive form lookup failed: %#v", items)
	}
	items, err = store.QueryItems(ctx, ItemQuery{
		Form:    "incarnon form",
		Filters: []ItemFilter{{Stat: "crit_multiplier", Op: ">=", Value: 3.4}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Name != "Soma Prime" {
		t.Fatalf("case-insensitive form filter failed: %#v", items)
	}

	items, err = store.QueryItems(ctx, ItemQuery{Name: "Soma Prime", WithForms: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("unexpected named lookup: %#v", items)
	}
	if items[0].Forms["Incarnon Form"]["crit_multiplier"] != 3.4 {
		t.Fatalf("missing incarnon form stats: %#v", items[0].Forms)
	}
	if got := items[0].FormNames(); len(got) != 1 || got[0] != "Incarnon Form" {
		t.Fatalf("unexpected form names %#v", got)
	}

	items, err = store.QueryItems(ctx, ItemQuery{
		Category: "Warframes",
		Filters:  []ItemFilter{{Stat: "armor", Op: ">=", Value: 300}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Name != "Valkyr Prime" {
		t.Fatalf("unexpected warframe lookup: %#v", items)
	}

	if _, err := store.QueryItems(ctx, ItemQuery{
		Filters: []ItemFilter{{Stat: "armor", Op: "DROP", Value: 1}},
	}); err == nil {
		t.Fatal("expected an unsupported operator error")
	}
}

func TestSuggestItemNames(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "items.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	records := []ItemRecord{
		{ID: "primed-continuity", Name: "Primed Continuity", Category: "Mods", ItemType: "Warframe Mod"},
		{ID: "primed-continuity-dupe", Name: "Primed Continuity", Category: "Mods", ItemType: "Warframe Mod"},
		{ID: "primed-convulsion", Name: "Primed Convulsion", Category: "Mods", ItemType: "Secondary Mod"},
		{ID: "continuity", Name: "Continuity", Category: "Mods", ItemType: "Warframe Mod"},
		{ID: "unrelated", Name: "Unrelated Item", Category: "Primary", ItemType: "Rifle"},
	}
	if err := store.ReplaceItems(ctx, "test", 1, records, "now"); err != nil {
		t.Fatal(err)
	}

	names, err := store.SuggestItemNames(ctx, "primed con", 25)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Primed Continuity", "Primed Convulsion"}
	if len(names) != len(want) {
		t.Fatalf("unexpected names: %#v", names)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("names[%d] = %q, want %q", i, names[i], want[i])
		}
	}

	names, err = store.SuggestItemNames(ctx, "continuity", 25)
	if err != nil {
		t.Fatal(err)
	}
	want = []string{"Continuity", "Primed Continuity"}
	if len(names) != len(want) {
		t.Fatalf("unexpected contains names: %#v", names)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("names[%d] = %q, want %q", i, names[i], want[i])
		}
	}

	names, err = store.SuggestItemNames(ctx, "  ", 25)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 0 {
		t.Fatalf("expected no suggestions for an empty query, got %#v", names)
	}
}

func TestEscapeLike(t *testing.T) {
	got := escapeLike(`a%b_c\d`)
	want := `a\%b\_c\\d`
	if got != want {
		t.Fatalf("escapeLike = %q, want %q", got, want)
	}
}

func TestLookupItemByName(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "items.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	records := []ItemRecord{
		{
			ID: "serration-flawed", Name: "Serration", Category: "Mods", ItemType: "Primary Mod",
			Rarity: "Uncommon", Tradable: true, Effects: []string{"+40% Damage"},
			Stats: []ItemStat{
				{Key: "max_rank", Value: 3, Raw: "3"},
				{Key: "base_drain", Value: 2, Raw: "2"},
			},
		},
		{
			ID: "serration", Name: "Serration", Category: "Mods", ItemType: "Primary Mod",
			Rarity: "Uncommon", Tradable: true, Effects: []string{"+165% Damage"},
			ImageURL: "https://wiki.warframe.com/images/SerrationMod.png",
			Stats: []ItemStat{
				{Key: "max_rank", Value: 10, Raw: "10"},
				{Key: "base_drain", Value: 4, Raw: "4"},
			},
		},
		{
			ID: "grimoire-npc", Name: "Grimoire", Category: "Secondary", ItemType: "Pistol",
			Stats: []ItemStat{{Key: "total_damage", Value: 25, Raw: "25"}},
		},
		{
			ID: "grimoire", Name: "Grimoire", Category: "Secondary", ItemType: "Pistol",
			Stats: []ItemStat{{Key: "total_damage", Value: 150, Raw: "150"}},
		},
	}
	if err := store.ReplaceItems(ctx, "test", 1, records, "now"); err != nil {
		t.Fatal(err)
	}

	item, ok, err := store.LookupItemByName(ctx, "serration")
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected Serration")
	}
	if item.ID != "serration" {
		t.Fatalf("looked up %q, want the max-rank Serration", item.ID)
	}
	if item.Rarity != "Uncommon" || !item.Tradable {
		t.Fatalf("unexpected mod metadata: %#v", item)
	}
	if item.Stats["max_rank"] != 10 || item.Stats["base_drain"] != 4 {
		t.Fatalf("unexpected Serration stats: %#v", item.Stats)
	}
	if len(item.Effects) != 1 || item.Effects[0] != "+165% Damage" {
		t.Fatalf("unexpected Serration effects: %#v", item.Effects)
	}
	if item.ImageURL != "https://wiki.warframe.com/images/SerrationMod.png" {
		t.Fatalf("unexpected Serration image %q", item.ImageURL)
	}

	item, ok, err = store.LookupItemByName(ctx, "GRIMOIRE")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || item.ID != "grimoire" {
		t.Fatalf("looked up %#v, want the highest-damage Grimoire", item)
	}
	if item.Stats["total_damage"] != 150 {
		t.Fatalf("unexpected Grimoire damage: %#v", item.Stats)
	}

	if _, ok, err := store.LookupItemByName(ctx, "missing item"); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Fatal("expected a missing item")
	}
}

func TestItemUnreleasedRoundTrip(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "items.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	records := []ItemRecord{
		{ID: "streamline", Name: "Streamline", Category: "Mods", ItemType: "Warframe Mod"},
		{
			ID: "primed-streamline", Name: "Primed Streamline", Category: "Mods", ItemType: "Warframe Mod",
			Unreleased: true,
		},
	}
	if err := store.ReplaceItems(ctx, "test", 2, records, "now"); err != nil {
		t.Fatal(err)
	}

	items, err := store.QueryItems(ctx, ItemQuery{Name: "Primed Streamline"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || !items[0].Unreleased {
		t.Fatalf("expected the unreleased flag in the query: %#v", items)
	}

	item, ok, err := store.LookupItemByName(ctx, "Primed Streamline")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || !item.Unreleased {
		t.Fatalf("expected the unreleased flag in the lookup: %#v", item)
	}

	item, ok, err = store.LookupItemByName(ctx, "Streamline")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || item.Unreleased {
		t.Fatalf("released items must not be flagged: %#v", item)
	}
}

func TestFindItemMentions(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "items.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	records := []ItemRecord{
		{ID: "primed-streamline", Name: "Primed Streamline", Category: "Mods", ItemType: "Warframe Mod", Unreleased: true},
		{ID: "streamline", Name: "Streamline", Category: "Mods", ItemType: "Warframe Mod"},
		{ID: "serration", Name: "Serration", Category: "Mods", ItemType: "Rifle Mod"},
		{ID: "mirage-prime", Name: "Mirage Prime", Category: "Warframes", ItemType: "Warframe"},
		{ID: "mk1-braton", Name: "MK1-Braton", Category: "Primary", ItemType: "Rifle"},
	}
	if err := store.ReplaceItems(ctx, "test", 2, records, "now"); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		text string
		want []string
	}{
		{"How to get Primed Streamline?", []string{"Primed Streamline"}},
		{"[Primed Streamline] worth it?", []string{"Primed Streamline"}},
		{"primed-streamline vs streamline", []string{"Primed Streamline", "Streamline"}},
		{"What does Serration do?", []string{"Serration"}},
		{"Is MK1 Braton good?", []string{"MK1-Braton"}},
		{"hello there", nil},
	}
	for _, tc := range cases {
		items, err := store.FindItemMentions(ctx, tc.text, 3)
		if err != nil {
			t.Fatalf("FindItemMentions(%q): %v", tc.text, err)
		}
		names := make([]string, 0, len(items))
		for _, item := range items {
			names = append(names, item.Name)
		}
		if strings.Join(names, ",") != strings.Join(tc.want, ",") {
			t.Errorf("FindItemMentions(%q) = %v, want %v", tc.text, names, tc.want)
		}
	}

	items, err := store.FindItemMentions(ctx, "primed streamline and streamline", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Name != "Primed Streamline" {
		t.Fatalf("limit was not applied: %#v", items)
	}
}
