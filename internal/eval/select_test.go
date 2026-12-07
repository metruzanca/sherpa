package eval

import "testing"

func testSet() *GoldenSet {
	return &GoldenSet{Questions: []Question{
		{ID: "serration", FactType: "items"},
		{ID: "shield-gating", FactType: "mechanics", ExpectGuidance: []string{"Shield Gating"}},
		{ID: "endo", FactType: "builds", ExpectGuidance: []string{"Endo farming methods, ranked"}},
	}}
}

func TestSelectUnionsCriteria(t *testing.T) {
	set := testSet()
	got := Select(set, Filter{IDs: []string{"serration"}, Guidance: []string{"Shield Gating"}})
	if len(got.Questions) != 2 {
		t.Fatalf("expected 2 questions, got %d", len(got.Questions))
	}
	if got.Questions[0].ID != "serration" || got.Questions[1].ID != "shield-gating" {
		t.Fatalf("unexpected order %v", []string{got.Questions[0].ID, got.Questions[1].ID})
	}
}

func TestSelectFactTypeIsCaseInsensitive(t *testing.T) {
	got := Select(testSet(), Filter{FactTypes: []string{"Mechanics"}})
	if len(got.Questions) != 1 || got.Questions[0].ID != "shield-gating" {
		t.Fatalf("unexpected selection %+v", got.Questions)
	}
}

func TestSelectEmptyMatchesNothing(t *testing.T) {
	if got := Select(testSet(), Filter{}); len(got.Questions) != 0 {
		t.Fatalf("expected no questions, got %d", len(got.Questions))
	}
	if got := Select(nil, Filter{IDs: []string{"serration"}}); len(got.Questions) != 0 {
		t.Fatalf("expected no questions from a nil set, got %d", len(got.Questions))
	}
}
