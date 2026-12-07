package eval

import "strings"

// Filter narrows a golden set to the questions a change can affect. Each list
// is a set of names; a question matches when it matches any list. An empty
// filter matches nothing, so an unfiltered run must skip Select entirely.
type Filter struct {
	IDs       []string
	FactTypes []string
	Guidance  []string
}

// Empty reports whether the filter names no question.
func (f Filter) Empty() bool {
	return len(f.IDs) == 0 && len(f.FactTypes) == 0 && len(f.Guidance) == 0
}

func (f Filter) matches(question Question) bool {
	for _, id := range f.IDs {
		if strings.EqualFold(strings.TrimSpace(id), question.ID) {
			return true
		}
	}
	for _, factType := range f.FactTypes {
		if strings.EqualFold(strings.TrimSpace(factType), question.FactType) {
			return true
		}
	}
	for _, want := range f.Guidance {
		for _, guide := range question.ExpectGuidance {
			if strings.EqualFold(strings.TrimSpace(want), strings.TrimSpace(guide)) {
				return true
			}
		}
	}
	return false
}

// Select returns a copy holding only the questions the filter names.
func Select(set *GoldenSet, filter Filter) *GoldenSet {
	selected := &GoldenSet{}
	if set == nil {
		return selected
	}
	for _, question := range set.Questions {
		if filter.matches(question) {
			selected.Questions = append(selected.Questions, question)
		}
	}
	return selected
}
