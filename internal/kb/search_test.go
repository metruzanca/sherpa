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
