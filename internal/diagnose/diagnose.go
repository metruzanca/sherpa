// Package diagnose classifies why an answer went wrong, so a missing source
// can be told apart from a source the answer already had.
package diagnose

import "strings"

// Stage is the failure bucket a trace lands in.
type Stage string

const (
	// Missing means no active page or guide covers the question.
	Missing Stage = "missing"
	// NotRetrieved means the corpus covers it, but retrieval did not return it.
	NotRetrieved Stage = "not-retrieved"
	// NotUsed means it was retrieved, but the answer did not cite it.
	NotUsed Stage = "not-used"
	// Cited means it was retrieved and the answer used it, so the number or
	// wording is the likely cause.
	Cited Stage = "cited"
	// Refused means no answer was given even though a source was in reach.
	Refused Stage = "refused"
	// Unknown means the trace could not separate coverage from reasoning.
	Unknown Stage = "unknown"
)

// Subject is one thing the question named, and what happened to it.
type Subject struct {
	Name      string
	InCorpus  bool
	Retrieved bool
	// Guide marks a matched curated guide. A guide is a source in reach even
	// though it has no public URL to cite.
	Guide bool
	URL   string
}

// Input is everything the classifier needs. It is deliberately data only, so
// the classification stays testable without a database or a model.
type Input struct {
	Answer     string
	Refused    bool
	Facts      int
	Guidance   int
	Items      int
	SourceURLs []string
	Subjects   []Subject
}

// Verdict is the rendered diagnosis for one answer.
type Verdict struct {
	Stage    Stage
	Sentence string
	Looked   []string
	Missing  []string
	Next     string
}

// Classify picks the stage that explains a wrong answer. It trusts named
// subjects first, then falls back to what retrieval returned, because a
// question that names nothing checkable still has a coverage answer.
func Classify(in Input) Verdict {
	if len(in.Subjects) == 0 {
		return classifyBlind(in)
	}

	verdict := Verdict{Stage: Unknown}
	covered := make([]Subject, 0, len(in.Subjects))
	retrieved := make([]Subject, 0, len(in.Subjects))
	for _, subject := range in.Subjects {
		if subject.InCorpus {
			covered = append(covered, subject)
		} else {
			verdict.Missing = appendUnique(verdict.Missing, subject.Name)
		}
		if subject.Retrieved {
			retrieved = append(retrieved, subject)
			if len(verdict.Looked) < 4 {
				verdict.Looked = appendUnique(verdict.Looked, subject.Name)
			}
		}
	}

	switch {
	case len(covered) == 0:
		verdict.Stage = Missing
		verdict.Sentence = "No active page or guide covers " + joinNames(verdict.Missing) + "."
		verdict.Next = "Coverage gap: ingest the source or write a guide."
	case len(retrieved) == 0:
		verdict.Stage = NotRetrieved
		verdict.Sentence = "The corpus covers " + joinNames(names(covered)) +
			", but it did not rank into the answer's sources."
		verdict.Next = "Retrieval problem: tune title matching, anchors, or section coverage."
	case in.Refused:
		verdict.Stage = Refused
		verdict.Sentence = "It refused, but " + joinNames(names(retrieved)) + " was in reach."
		verdict.Next = "Check why the refusal gate fired."
	case hasGuide(retrieved) || cited(in.Answer, retrieved) || cited(in.Answer, urls(in.SourceURLs)):
		verdict.Stage = Cited
		verdict.Sentence = "A source for " + joinNames(names(retrieved)) + " was in reach and the answer used it."
		verdict.Next = "Check the number or claim against that source: the guide or prompt is the likely cause."
	default:
		verdict.Stage = NotUsed
		verdict.Sentence = joinNames(names(retrieved)) + " was retrieved, but the answer did not cite it."
		verdict.Next = "Check the prompt emphasis or the guide wording."
	}
	return verdict
}

// classifyBlind handles a question with no checkable subject. Coverage is
// still decidable from whether retrieval returned anything at all.
func classifyBlind(in Input) Verdict {
	verdict := Verdict{Stage: Unknown}
	hasSources := in.Facts+in.Guidance > 0
	switch {
	case in.Refused && !hasSources && in.Items == 0:
		verdict.Stage = Missing
		verdict.Sentence = "Nothing in the active corpus matched this question."
		verdict.Next = "Coverage gap: the question may name something the wiki and guides do not cover."
	case in.Refused:
		verdict.Stage = Refused
		verdict.Sentence = "It refused, but a source was in reach."
		verdict.Next = "Check why the refusal gate fired."
	case !hasSources:
		// A social, fashion, meta, or live answer legitimately has no corpus
		// source. The trace cannot call that a miss.
		verdict.Sentence = "The answer used no corpus source, so there is nothing to check."
		verdict.Next = "React on a game answer, or ask with the item or page name."
	case cited(in.Answer, urls(in.SourceURLs)):
		verdict.Stage = Cited
		verdict.Sentence = "The answer cited a retrieved source, so the source was in reach."
		verdict.Next = "Check the number or claim against that source: the guide or prompt is the likely cause."
	default:
		verdict.Stage = NotUsed
		verdict.Sentence = "Sources were retrieved, but the answer did not cite them."
		verdict.Next = "Check the prompt emphasis or the guide wording."
	}
	return verdict
}

func hasGuide(subjects []Subject) bool {
	for _, subject := range subjects {
		if subject.Guide {
			return true
		}
	}
	return false
}

// cited reports whether the answer links a source. A failed link check is not
// proof of a bad number, so the classifier only uses it to pick between the two
// reachable-source stages.
func cited(answer string, sources []Subject) bool {
	for _, source := range sources {
		if source.URL != "" && strings.Contains(answer, source.URL) {
			return true
		}
	}
	return false
}

func urls(list []string) []Subject {
	out := make([]Subject, 0, len(list))
	for _, url := range list {
		if strings.TrimSpace(url) != "" {
			out = append(out, Subject{URL: url})
		}
	}
	return out
}

func names(subjects []Subject) []string {
	out := make([]string, 0, len(subjects))
	for _, subject := range subjects {
		out = appendUnique(out, subject.Name)
	}
	return out
}

func joinNames(items []string) string {
	switch len(items) {
	case 0:
		return "the named subject"
	case 1:
		return items[0]
	case 2:
		return items[0] + " and " + items[1]
	default:
		return strings.Join(items[:2], ", ") + ", and " + items[2]
	}
}

func appendUnique(items []string, value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return items
	}
	for _, item := range items {
		if strings.EqualFold(item, value) {
			return items
		}
	}
	return append(items, value)
}
