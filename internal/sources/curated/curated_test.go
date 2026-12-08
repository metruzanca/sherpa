package curated

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRelatedPagesDedupesAcrossGuides(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"one.md": `---
title: One
related_pages:
  - Serration
  - Heavy_Caliber
---

# One

Serration and Heavy Caliber are additive with each other in a way that matters.
`,
		"two.md": `---
title: Two
related_pages:
  - serration
  - Galvanized_Aptitude
---

# Two

Galvanized Aptitude is a gun version of the same status-scaling bonus.
`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	pages, err := New(dir).RelatedPages(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 3 {
		t.Fatalf("expected 3 unique pages, got %#v", pages)
	}
	if pages[0] != "Serration" || pages[1] != "Heavy_Caliber" || pages[2] != "Galvanized_Aptitude" {
		t.Fatalf("unexpected pages: %#v", pages)
	}
}

func TestFetchMarkdown(t *testing.T) {
	dir := t.TempDir()
	content := `---
title: Build Principles
patch: "1999"
author: metruzanca
audience: new
build: true
priority: 7
related_pages:
  - Serration
  - Heavy_Caliber
---

# Build Principles

## Do not stack base damage

Why: Serration and Heavy Caliber are additive with each other, so the second one gives less than it looks.

### Example

100 base damage with Serration is 265. Adding Heavy Caliber is 430, only a 62% gain over 265.
`
	path := filepath.Join(dir, "principles.md")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	client := New(dir)
	refs, err := client.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0] != "principles.md" {
		t.Fatalf("unexpected refs: %#v", refs)
	}

	doc, err := client.Fetch(context.Background(), "principles.md")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Title != "Build Principles" {
		t.Fatalf("unexpected title %q", doc.Title)
	}
	if doc.Patch != "1999" {
		t.Fatalf("unexpected patch %q", doc.Patch)
	}
	if doc.Audience != "new" || doc.Priority != 7 {
		t.Fatalf("unexpected metadata: audience=%q priority=%d", doc.Audience, doc.Priority)
	}
	if !doc.Build {
		t.Fatal("expected build marker")
	}
	if len(doc.RelatedPages) != 2 || doc.RelatedPages[0] != "Serration" {
		t.Fatalf("unexpected related pages: %#v", doc.RelatedPages)
	}
	if len(doc.Sections) != 2 {
		t.Fatalf("expected 2 sections, got %d: %#v", len(doc.Sections), doc.Sections)
	}
	if doc.Sections[0].Heading != "Do not stack base damage" {
		t.Fatalf("unexpected heading %q", doc.Sections[0].Heading)
	}
	if !strings.Contains(doc.Sections[1].Heading, "Example") {
		t.Fatalf("unexpected nested heading %q", doc.Sections[1].Heading)
	}
}
