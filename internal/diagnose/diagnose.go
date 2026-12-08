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
	// NotUsed means it was retrieved, but the answer did not use it.
	NotUsed Stage = "not-used"
	// Cited means it was retrieved and the answer used it, so the answer text
	// is the likely cause.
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
	Guide   bool
	URL     string
	Heading string
	Excerpt string
}

// Source is the one chunk worth showing next to the answer. Used says whether
// the answer linked it.
type Source struct {
	Title   string
	Heading string
	URL     string
	Excerpt string
	Guide   bool
	Used    bool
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
	Source   *Source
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
		verdict.Next = "Coverage gap: add the source or write a guide."
	case len(retrieved) == 0:
		verdict.Stage = NotRetrieved
		verdict.Sentence = "The corpus covers " + joinNames(names(covered)) +
			", but this question did not bring it back."
		verdict.Next = "Retrieval gap: check the query and title match."
	case in.Refused:
		verdict.Stage = Refused
		verdict.Sentence = "It refused, but " + joinNames(names(retrieved)) + " was available."
		verdict.Next = "Check why the refusal gate fired."
		verdict.Source = pickSource(in.Answer, retrieved)
	case hasGuide(retrieved) || cited(in.Answer, retrieved) || cited(in.Answer, urls(in.SourceURLs)):
		verdict.Stage = Cited
		verdict.Sentence = "The answer used " + joinNames(names(retrieved)) +
			". The data was there, so the mistake is in the answer, not in the sources."
		verdict.Next = "Compare the answer with the source below."
		verdict.Source = pickSource(in.Answer, retrieved)
	default:
		verdict.Stage = NotUsed
		verdict.Sentence = joinNames(names(retrieved)) + " was retrieved, but the answer did not use it."
		verdict.Next = "Check why the answer skipped the source."
		verdict.Source = pickSource(in.Answer, retrieved)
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
		verdict.Sentence = "Nothing in the wiki or guides matched this question."
		verdict.Next = "Coverage gap: add the source or write a guide."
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
		verdict.Next = "Compare the answer with the source."
		verdict.Source = &Source{URL: firstURL(in.Answer, in.SourceURLs), Used: true}
	default:
		verdict.Stage = NotUsed
		verdict.Sentence = "Sources were retrieved, but the answer did not cite them."
		verdict.Next = "Check why the answer skipped the source."
	}
	return verdict
}

// pickSource returns the chunk worth showing next to the answer. A cited
// source with an excerpt wins, then any cited source, then the first retrieved
// subject that has text to show.
func pickSource(answer string, subjects []Subject) *Source {
	var first, firstExcerpt, used, usedExcerpt *Subject
	for i := range subjects {
		subject := &subjects[i]
		if !subject.Retrieved {
			continue
		}
		if first == nil {
			first = subject
		}
		if firstExcerpt == nil && subject.Excerpt != "" {
			firstExcerpt = subject
		}
		isUsed := subject.Guide || (subject.URL != "" && strings.Contains(answer, subject.URL))
		if !isUsed {
			continue
		}
		if used == nil {
			used = subject
		}
		if usedExcerpt == nil && subject.Excerpt != "" {
			usedExcerpt = subject
		}
	}
	switch {
	case usedExcerpt != nil:
		return sourceOf(*usedExcerpt, true)
	case used != nil:
		return sourceOf(*used, true)
	case firstExcerpt != nil:
		return sourceOf(*firstExcerpt, false)
	case first != nil:
		return sourceOf(*first, false)
	default:
		return nil
	}
}

func sourceOf(subject Subject, used bool) *Source {
	return &Source{
		Title:   subject.Name,
		Heading: subject.Heading,
		URL:     subject.URL,
		Excerpt: subject.Excerpt,
		Guide:   subject.Guide,
		Used:    used,
	}
}

func firstURL(answer string, sources []string) string {
	for _, source := range sources {
		if source != "" && strings.Contains(answer, source) {
			return source
		}
	}
	return ""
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
