package eval

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Affected is the selection implied by a set of changed files.
type Affected struct {
	// Filter names the questions a guide change touches. It is ignored when
	// All is set.
	Filter Filter
	// All reports that the change can affect every question.
	All bool
	// Reasons explains each decision, one line per changed file.
	Reasons []string
	// Warnings flag a change that could not be mapped safely.
	Warnings []string
}

// AffectedQuestions maps changed repository paths to the golden questions a
// change can affect. A path that cannot be mapped safely selects the full set.
// guideTitle resolves a curated guide path to its frontmatter title; it may be
// nil, in which case any guide change selects the full set.
func AffectedQuestions(changed []string, set *GoldenSet, guideTitle func(path string) (string, bool)) Affected {
	var affected Affected
	seen := make(map[string]bool)
	for _, raw := range changed {
		file := filepath.ToSlash(strings.TrimSpace(raw))
		if file == "" || seen[file] {
			continue
		}
		seen[file] = true

		switch {
		case strings.HasSuffix(file, "_test.go"):
			affected.Reasons = append(affected.Reasons, file+" -> no questions (test only)")

		case file == "eval/warframe.yaml":
			affected.All = true
			affected.Reasons = append(affected.Reasons, file+" -> all questions")

		case strings.HasPrefix(file, "eval/"):
			affected.Reasons = append(affected.Reasons, file+" -> no questions (report only)")

		case strings.HasPrefix(file, "curated/"):
			title, ok := "", false
			if guideTitle != nil {
				title, ok = guideTitle(file)
			}
			if !ok || strings.TrimSpace(title) == "" {
				affected.All = true
				affected.Reasons = append(affected.Reasons, file+" -> all questions (cannot resolve guide title)")
				continue
			}
			affected.Filter.Guidance = append(affected.Filter.Guidance, title)
			affected.Reasons = append(affected.Reasons, fmt.Sprintf("%s -> guidance %q", file, title))

		case corePath(file):
			affected.All = true
			affected.Reasons = append(affected.Reasons, file+" -> all questions")

		case surfacePath(file):
			affected.Reasons = append(affected.Reasons, file+" -> no questions")

		default:
			affected.All = true
			affected.Reasons = append(affected.Reasons, file+" -> all questions (unmapped)")
		}
	}

	if !affected.All && set != nil && !affected.Filter.Empty() {
		if len(Select(set, affected.Filter).Questions) == 0 {
			affected.Warnings = append(affected.Warnings,
				"the changed guides match no question; add one expecting that guidance",
			)
			affected.Filter = Filter{}
			affected.All = true
		}
	}
	return affected
}

func corePath(file string) bool {
	for _, prefix := range []string{
		"internal/agent/",
		"internal/config/",
		"internal/eval/",
		"internal/ingest/",
		"internal/items/",
		"internal/kb/",
		"internal/llm/",
		"internal/price/",
		"internal/retrieve/",
		"internal/riven/",
		"internal/source/",
		"internal/sources/",
		"internal/worldstate/",
		"config/",
	} {
		if strings.HasPrefix(file, prefix) {
			return true
		}
	}
	return file == "go.mod" || file == "go.sum"
}

func surfacePath(file string) bool {
	for _, prefix := range []string{
		"cmd/",
		"docs/",
		"internal/admin/",
		"internal/dashboard/",
		"internal/discord/",
		"data/",
		".opencode/",
		".github/",
	} {
		if strings.HasPrefix(file, prefix) {
			return true
		}
	}
	switch file {
	case "AGENTS.md", "README.md", "GLOSSARY.md", "AI.md", "LICENSE",
		"Dockerfile", "docker-entrypoint.sh", ".dockerignore", ".gitignore",
		".env.example", "opencode.json":
		return true
	}
	return false
}
