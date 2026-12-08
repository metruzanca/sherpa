// Package exemplar loads style examples that show the model how a good answer
// for one kind of question is shaped.
//
// An exemplar is prompt furniture, not knowledge. It teaches voice, length, and
// order. It never becomes a fact source, so it lives outside curated/warframe
// and is never ingested or retrieved.
package exemplar

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Intent keys. One file holds one intent.
const (
	Definition = "definition"
	Stat       = "stat"
	Compare    = "compare"
	Build      = "build"
	Farm       = "farm"
	Price      = "price"
)

// Intents lists every intent the loader accepts.
var Intents = []string{Definition, Stat, Compare, Build, Farm, Price}

// Pair is one question and the answer shape to imitate.
type Pair struct {
	Question string `yaml:"question"`
	Answer   string `yaml:"answer"`
}

// File is one intent's exemplars.
type File struct {
	Intent     string `yaml:"intent"`
	ReviewedAt string `yaml:"reviewed_at"`
	Source     string `yaml:"source"`
	Why        string `yaml:"why"`
	Pairs      []Pair `yaml:"pairs"`
}

// Set holds loaded exemplars keyed by intent.
type Set struct {
	byIntent map[string][]Pair
}

// Load reads every YAML file in dir. A missing directory is an empty set, so a
// deployment without exemplars still runs.
func Load(dir string) (*Set, error) {
	set := &Set{byIntent: map[string][]Pair{}}
	if strings.TrimSpace(dir) == "" {
		return set, nil
	}
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return set, nil
	}
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".yaml") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("cannot read exemplars: %w", err)
		}
		var file File
		if err := yaml.Unmarshal(data, &file); err != nil {
			return fmt.Errorf("cannot parse %s: %w", path, err)
		}
		if !known(file.Intent) {
			return fmt.Errorf("%s: intent %q is not one of %v", path, file.Intent, Intents)
		}
		if len(file.Pairs) == 0 {
			return fmt.Errorf("%s: intent %s has no pairs", path, file.Intent)
		}
		if _, dup := set.byIntent[file.Intent]; dup {
			return fmt.Errorf("%s: intent %s is defined twice", path, file.Intent)
		}
		set.byIntent[file.Intent] = file.Pairs
		return nil
	})
	if err != nil {
		return nil, err
	}
	return set, nil
}

// Pairs returns the exemplars for one intent.
func (s *Set) Pairs(intent string) []Pair {
	if s == nil {
		return nil
	}
	return s.byIntent[intent]
}

// Len reports how many exemplars are loaded.
func (s *Set) Len() int {
	if s == nil {
		return 0
	}
	total := 0
	for _, pairs := range s.byIntent {
		total += len(pairs)
	}
	return total
}

// Block renders the exemplars for a question. It returns "" when nothing
// matches, so the prompt does not carry an empty block.
func (s *Set) Block(question string) string {
	if s == nil {
		return ""
	}
	pairs := s.byIntent[DetectIntent(question)]
	if len(pairs) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "<exemplars intent=\"%s\">\n", DetectIntent(question))
	b.WriteString("These examples show the answer shape, length, and voice for this kind of question. Copy the shape, not the content. Each example links its own number inline; do the same for your number, using a URL from FACTS, GUIDANCE, item_data, or a tool result. Never copy an example's link, and never reuse a name, number, or fact from an example unless one of them also appears in FACTS, GUIDANCE, item_data, or a tool result.\n")
	for _, pair := range pairs {
		fmt.Fprintf(&b, "<example question=\"%s\">\n%s\n</example>\n", escapeAttr(pair.Question), escapeText(pair.Answer))
	}
	b.WriteString("</exemplars>")
	return b.String()
}

// DetectIntent guesses which shape a question wants. It is deliberately cheap
// and deterministic: the answer shape is a style decision, not a model call.
func DetectIntent(question string) string {
	lower := strings.ToLower(strings.TrimSpace(question))
	if lower == "" {
		return ""
	}
	switch {
	case containsAny(lower, "which ", "what are the best", "whats the best", "what's the best", "highest ", "lowest ", "list ", "how many ", "top "):
		return Compare
	case containsAny(lower, "build", " mod", "mods", "loadout", "modding"):
		return Build
	case containsAny(lower, "farm", "where do i get", "where to get", "how do i get", "how to get", "drop ", "drops ", "where does"):
		return Farm
	case containsAny(lower, "price", "worth", "platinum", " sell", "cost", "market", "trade"):
		return Price
	case containsAny(lower, "how much", "what is the", "what's the", "whats the", "base ", "max ", "multiplier", "chance", "damage", "range", "duration", "strength", "efficiency", "armor", "health", "shield"):
		return Stat
	case containsAny(lower, "what does", "what is", "what are", "what's", "whats", "who is", "who's"):
		return Definition
	}
	return ""
}

func known(intent string) bool {
	for _, candidate := range Intents {
		if candidate == intent {
			return true
		}
	}
	return false
}

func containsAny(text string, phrases ...string) bool {
	for _, phrase := range phrases {
		if strings.Contains(text, phrase) {
			return true
		}
	}
	return false
}

func escapeAttr(text string) string {
	replacer := strings.NewReplacer("&", "&amp;", `"`, "&quot;", "<", "&lt;", ">", "&gt;", "\n", " ")
	return replacer.Replace(text)
}

// escapeText keeps an example from closing its own XML-ish tag. The prompt
// itself is trusted, so only tag characters are escaped.
func escapeText(text string) string {
	replacer := strings.NewReplacer("</example>", "", "</exemplars>", "", "<example", "")
	return replacer.Replace(strings.TrimSpace(text))
}
