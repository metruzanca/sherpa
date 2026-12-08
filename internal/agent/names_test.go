package agent

import "testing"

func testNames() *NameSet {
	return NewNameSet([]ItemName{
		{Name: "Point Strike", Category: "Mods"},
		{Name: "Vital Sense", Category: "Mods"},
		{Name: "Galvanized Chamber", Category: "Mods"},
		{Name: "Hunter Munitions", Category: "Mods"},
		{Name: "Serration", Category: "Mods"},
		{Name: "Fast Hands", Category: "Mods"},
		{Name: "Kavat's Grace", Category: "Mods"},
		{Name: "Burston Prime", Category: "Primary"},
		{Name: "Gauss", Category: "Warframes"},
	})
}

func TestNameSetFindsLongestMatch(t *testing.T) {
	names := testNames().Find("Use Galvanized Chamber and Point Strike with Serration.")
	if len(names) != 3 {
		t.Fatalf("expected three names, got %#v", names)
	}
	if names[0].Name != "Galvanized Chamber" || names[1].Name != "Point Strike" || names[2].Name != "Serration" {
		t.Fatalf("unexpected names: %#v", names)
	}
}

func TestNameSetIgnoresLowercaseProse(t *testing.T) {
	names := testNames().Find("you need fast hands and a point strike")
	if len(names) != 0 {
		t.Fatalf("lowercase prose was treated as item names: %#v", names)
	}
}

func TestNameSetHandlesApostrophes(t *testing.T) {
	names := testNames().Find("Kavat's Grace is a companion mod.")
	if len(names) != 1 || names[0].Name != "Kavat's Grace" {
		t.Fatalf("apostrophe name was not matched: %#v", names)
	}
}

func TestNameSetMatchesPossessive(t *testing.T) {
	names := testNames().Find("Gauss's passive is strong.")
	if len(names) != 1 || names[0].Name != "Gauss" {
		t.Fatalf("possessive name was not matched: %#v", names)
	}
}

func TestNameSetDoesNotMatchSubstring(t *testing.T) {
	names := testNames().Find("Strike the target.")
	if len(names) != 0 {
		t.Fatalf("substring was treated as a name: %#v", names)
	}
}
