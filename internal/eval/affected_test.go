package eval

import "testing"

func TestAffectedQuestionsMapsGuides(t *testing.T) {
	titles := map[string]string{
		"curated/warframe/shield-gating.md": "Shield Gating",
	}
	guideTitle := func(path string) (string, bool) {
		title, ok := titles[path]
		return title, ok
	}

	set := testSet()
	affected := AffectedQuestions([]string{"curated/warframe/shield-gating.md"}, set, guideTitle)
	if affected.All {
		t.Fatal("a guide change must not select every question")
	}
	selected := Select(set, affected.Filter)
	if len(selected.Questions) != 1 || selected.Questions[0].ID != "shield-gating" {
		t.Fatalf("unexpected selection %+v", selected.Questions)
	}
}

func TestAffectedQuestionsSurfacePathsSelectNothing(t *testing.T) {
	for _, path := range []string{
		"internal/admin/app.gth",
		"internal/dashboard/dashboard.go",
		"internal/discord/bot.go",
		"cmd/sherpa/main.go",
		"AGENTS.md",
		"internal/kb/store_test.go",
		"eval/results.json",
	} {
		affected := AffectedQuestions([]string{path}, testSet(), nil)
		if affected.All {
			t.Fatalf("%s should not select every question", path)
		}
		if got := Select(testSet(), affected.Filter); len(got.Questions) != 0 {
			t.Fatalf("%s should select no questions, got %d", path, len(got.Questions))
		}
	}
}

func TestAffectedQuestionsCorePathsSelectAll(t *testing.T) {
	for _, path := range []string{
		"internal/retrieve/retrieve.go",
		"internal/agent/agent.go",
		"internal/ingest/ingest.go",
		"internal/riven/grade.go",
		"internal/sources/warframe/warframe.go",
		"config/warframe.yaml",
		"eval/warframe.yaml",
		"go.mod",
	} {
		if affected := AffectedQuestions([]string{path}, testSet(), nil); !affected.All {
			t.Fatalf("%s should select every question", path)
		}
	}
}

func TestAffectedQuestionsUnknownPathSelectsAll(t *testing.T) {
	if affected := AffectedQuestions([]string{"mystery/file.go"}, testSet(), nil); !affected.All {
		t.Fatal("an unmapped path should fall back to every question")
	}
}

func TestAffectedQuestionsNewGuideWithoutQuestionSelectsAll(t *testing.T) {
	guideTitle := func(string) (string, bool) { return "Brand New Guide", true }
	affected := AffectedQuestions([]string{"curated/warframe/brand-new.md"}, testSet(), guideTitle)
	if !affected.All {
		t.Fatal("a guide with no matching question should fall back to every question")
	}
	if len(affected.Warnings) == 0 {
		t.Fatal("expected a warning about the missing question")
	}
}

func TestAffectedQuestionsDeletedGuideSelectsAll(t *testing.T) {
	affected := AffectedQuestions([]string{"curated/warframe/shield-gating.md"}, testSet(), func(string) (string, bool) {
		return "", false
	})
	if !affected.All {
		t.Fatal("a guide that cannot be resolved should fall back to every question")
	}
}

func TestAffectedQuestionsIgnoresDuplicates(t *testing.T) {
	guideTitle := func(string) (string, bool) { return "Shield Gating", true }
	affected := AffectedQuestions([]string{
		"curated/warframe/shield-gating.md",
		"curated/warframe/shield-gating.md",
	}, testSet(), guideTitle)
	if len(affected.Filter.Guidance) != 1 {
		t.Fatalf("expected one guidance entry, got %v", affected.Filter.Guidance)
	}
}
