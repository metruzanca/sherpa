package kb

import (
	"context"
	"path/filepath"
	"testing"
)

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
			WikiURL: "https://wiki.warframe.com/w/Soma/Prime",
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
	if err := store.ReplaceItems(ctx, "test-1", records, "now"); err != nil {
		t.Fatal(err)
	}
	version, err := store.ItemSyncVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if version != "test-1" {
		t.Fatalf("unexpected sync version %q", version)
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
