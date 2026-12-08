package curated

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// TestBuildCoverageMatchesGuides keeps the meta guide that answers "how many
// Warframes do you have builds for" from drifting away from the real files.
// Adding or renaming a build means updating build-coverage.md in the same
// change, which is the point: a stale count is worse than no count.
func TestBuildCoverageMatchesGuides(t *testing.T) {
	root := filepath.Join("..", "..", "..", "curated", "warframe")
	client := New(root)
	ctx := context.Background()
	refs, err := client.List(ctx)
	if err != nil {
		t.Fatal(err)
	}

	var builds []string
	frames := map[string]bool{}
	for _, ref := range refs {
		doc, err := client.Fetch(ctx, ref)
		if err != nil {
			t.Fatalf("%s: %v", ref, err)
		}
		if !doc.Build {
			continue
		}
		builds = append(builds, doc.Title)
		frame, _, ok := strings.Cut(ref, "-build-")
		if !ok {
			t.Errorf("%s sets build: true but its filename is not <frame>-build-<variant>.md", ref)
			continue
		}
		frames[frame] = true
		if _, err := os.Stat(filepath.Join(root, frame+".md")); err != nil {
			t.Errorf("%s has no kit guide at %s.md", ref, frame)
		}
	}

	coveragePath := filepath.Join(root, "build-coverage.md")
	data, err := os.ReadFile(coveragePath)
	if err != nil {
		t.Fatalf("cannot read build-coverage.md: %v", err)
	}
	text := string(data)

	heading := regexp.MustCompile(`## Sherpa has (\d+) tested builds across (\d+) Warframes`)
	match := heading.FindStringSubmatch(text)
	if match == nil {
		t.Fatalf("build-coverage.md is missing the count heading %q", heading.String())
	}
	if got, want := match[1], fmt.Sprint(len(builds)); got != want {
		t.Errorf("build-coverage.md says %s tested builds, guides have %s", got, want)
	}
	if got, want := match[2], fmt.Sprint(len(frames)); got != want {
		t.Errorf("build-coverage.md says %s Warframes, guides have %s", got, want)
	}

	sort.Strings(builds)
	var missing []string
	for _, title := range builds {
		if !strings.Contains(text, title) {
			missing = append(missing, title)
		}
	}
	if len(missing) > 0 {
		t.Errorf("build-coverage.md does not list: %s", strings.Join(missing, ", "))
	}
}
