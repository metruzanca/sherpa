package kb

import "testing"

func TestHeadingBoosts(t *testing.T) {
	overview := []string{"Overview", "Mod > Overview", "Mod/Prime > Overview"}
	for _, heading := range overview {
		if !isOverviewHeading(heading) {
			t.Errorf("expected %q to be an overview heading", heading)
		}
	}
	if isOverviewHeading("Mod > Notes") {
		t.Fatal("notes should not be an overview heading")
	}

	acquisition := []string{"Acquisition", "Mirage/Prime > Acquisition", "Serration > Drop Locations", "Boss > Rewards"}
	for _, heading := range acquisition {
		if !isAcquisitionHeading(heading) {
			t.Errorf("expected %q to be an acquisition heading", heading)
		}
	}
	if isAcquisitionHeading("Mod > Notes") {
		t.Fatal("notes should not be an acquisition heading")
	}
}

func TestNormalizeTitle(t *testing.T) {
	cases := map[string]string{
		"The Steel Path": "steel path",
		"Heavy_Caliber":  "heavy caliber",
		"  Star Chart ":  "star chart",
	}
	for input, want := range cases {
		if got := normalizeTitle(input); got != want {
			t.Errorf("normalizeTitle(%q) = %q, want %q", input, got, want)
		}
	}
	if !sameTitle("The Steel Path", "steel path") {
		t.Fatal("expected titles to match")
	}
	if sameTitle("Incarnon", "Bo Incarnon Genesis") {
		t.Fatal("unexpected title match")
	}
}
