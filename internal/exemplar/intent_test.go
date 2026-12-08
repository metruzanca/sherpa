package exemplar

import "testing"

func TestDetectIntent(t *testing.T) {
	tests := []struct {
		question string
		want     string
	}{
		{"What does Serration do?", Definition},
		{"what is endo", Definition},
		{"What is the crit multiplier of Soma Prime?", Stat},
		{"How much damage does Volt's Shock deal?", Stat},
		{"What's the max range possible for Volt's Discharge?", Stat},
		{"Which primaries have at least 3x crit damage?", Compare},
		{"Which warframes have at least 300 armor?", Compare},
		{"What are the best primaries right now?", Compare},
		{"How do I build Ash?", Build},
		{"what mods go on Soma Prime", Build},
		{"give me a Volt loadout", Build},
		{"How do I farm endo?", Farm},
		{"where do I get Kuva", Farm},
		{"How much is Soma Prime worth?", Price},
		{"what is the price of Arcane Energize", Price},
		{"", ""},
		{"hello there", ""},
	}
	for _, test := range tests {
		if got := DetectIntent(test.question); got != test.want {
			t.Errorf("DetectIntent(%q) = %q, want %q", test.question, got, test.want)
		}
	}
}

func TestDetectIntentPrefersCompareOverDefinition(t *testing.T) {
	if got := DetectIntent("what are the highest crit chance secondaries"); got != Compare {
		t.Errorf("got %q, want compare", got)
	}
}

func TestDetectIntentPrefersPriceOverHowMuch(t *testing.T) {
	if got := DetectIntent("how much is Primed Continuity worth"); got != Price {
		t.Errorf("got %q, want price", got)
	}
}
