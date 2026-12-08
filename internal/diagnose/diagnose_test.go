package diagnose

import (
	"strings"
	"testing"
)

func TestClassifyMissing(t *testing.T) {
	verdict := Classify(Input{
		Answer:   "I don't have a sourced answer for that, so I won't guess.",
		Refused:  true,
		Subjects: []Subject{{Name: "Vinquibus", InCorpus: false}},
	})
	if verdict.Stage != Missing {
		t.Fatalf("stage = %q, want %q", verdict.Stage, Missing)
	}
	if len(verdict.Missing) != 1 || verdict.Missing[0] != "Vinquibus" {
		t.Fatalf("missing = %v", verdict.Missing)
	}
	if verdict.Looked != nil {
		t.Fatalf("looked = %v, want none", verdict.Looked)
	}
}

func TestClassifyNotRetrieved(t *testing.T) {
	verdict := Classify(Input{
		Subjects: []Subject{{Name: "Serration", InCorpus: true, Retrieved: false}},
	})
	if verdict.Stage != NotRetrieved {
		t.Fatalf("stage = %q, want %q", verdict.Stage, NotRetrieved)
	}
}

func TestClassifyRefusedWithSource(t *testing.T) {
	verdict := Classify(Input{
		Refused: true,
		Subjects: []Subject{{
			Name: "Serration", InCorpus: true, Retrieved: true,
			URL: "https://wiki.warframe.com/w/Serration",
		}},
	})
	if verdict.Stage != Refused {
		t.Fatalf("stage = %q, want %q", verdict.Stage, Refused)
	}
}

func TestClassifyCited(t *testing.T) {
	verdict := Classify(Input{
		Answer: "Serration adds [base damage](https://wiki.warframe.com/w/Serration) to rifles.",
		Subjects: []Subject{{
			Name: "Serration", InCorpus: true, Retrieved: true,
			URL: "https://wiki.warframe.com/w/Serration",
		}},
	})
	if verdict.Stage != Cited {
		t.Fatalf("stage = %q, want %q", verdict.Stage, Cited)
	}
}

func TestClassifyGuideInReach(t *testing.T) {
	verdict := Classify(Input{
		Answer:   "Use Corrosive. It strips armor.",
		Subjects: []Subject{{Name: "Armor stripping", InCorpus: true, Retrieved: true, Guide: true}},
	})
	if verdict.Stage != Cited {
		t.Fatalf("stage = %q, want %q", verdict.Stage, Cited)
	}
}

func TestClassifyNotUsed(t *testing.T) {
	verdict := Classify(Input{
		Answer: "It does something else.",
		Subjects: []Subject{{
			Name: "Serration", InCorpus: true, Retrieved: true,
			URL: "https://wiki.warframe.com/w/Serration",
		}},
	})
	if verdict.Stage != NotUsed {
		t.Fatalf("stage = %q, want %q", verdict.Stage, NotUsed)
	}
}

func TestClassifyUnknown(t *testing.T) {
	verdict := Classify(Input{Answer: "hello"})
	if verdict.Stage != Unknown {
		t.Fatalf("stage = %q, want %q", verdict.Stage, Unknown)
	}
}

func TestClassifyRefusedWithoutSubject(t *testing.T) {
	verdict := Classify(Input{Refused: true})
	if verdict.Stage != Missing {
		t.Fatalf("stage = %q, want %q", verdict.Stage, Missing)
	}
}

func TestClassifyBlindRefusalWithSources(t *testing.T) {
	verdict := Classify(Input{Refused: true, Facts: 2})
	if verdict.Stage != Refused {
		t.Fatalf("stage = %q, want %q", verdict.Stage, Refused)
	}
}

func TestClassifyBlindCitation(t *testing.T) {
	verdict := Classify(Input{
		Answer:     "Serration adds [base damage](https://wiki.warframe.com/w/Serration).",
		Facts:      1,
		SourceURLs: []string{"https://wiki.warframe.com/w/Serration"},
	})
	if verdict.Stage != Cited {
		t.Fatalf("stage = %q, want %q", verdict.Stage, Cited)
	}
}

func TestClassifyCitedSource(t *testing.T) {
	verdict := Classify(Input{
		Answer: "Serration adds [base damage](https://wiki.warframe.com/w/Serration) to rifles.",
		Subjects: []Subject{{
			Name:     "Serration",
			InCorpus: true, Retrieved: true,
			URL:     "https://wiki.warframe.com/w/Serration",
			Heading: "Serration > Stats",
			Excerpt: "Serration adds base damage to rifles.",
		}},
	})
	if verdict.Stage != Cited {
		t.Fatalf("stage = %q, want %q", verdict.Stage, Cited)
	}
	if verdict.Source == nil {
		t.Fatal("expected a source")
	}
	if !verdict.Source.Used {
		t.Fatal("expected the source to be marked used")
	}
	if verdict.Source.Excerpt == "" {
		t.Fatal("expected the source excerpt")
	}
	if strings.Contains(strings.ToLower(verdict.Next), "prompt") {
		t.Fatalf("next still mentions the prompt: %q", verdict.Next)
	}
	if strings.Contains(strings.ToLower(verdict.Next), "guide or") {
		t.Fatalf("next still points at a vague cause: %q", verdict.Next)
	}
}

func TestJoinNames(t *testing.T) {
	cases := []struct {
		in   []string
		want string
	}{
		{nil, "the named subject"},
		{[]string{"a"}, "a"},
		{[]string{"a", "b"}, "a and b"},
		{[]string{"a", "b", "c"}, "a, b, and c"},
	}
	for _, tc := range cases {
		if got := joinNames(tc.in); got != tc.want {
			t.Fatalf("joinNames(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
