// Package curated reads maintainer-written Markdown guidance.
package curated

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/metruzanca/sherpa/internal/source"
	"gopkg.in/yaml.v3"
)

// Client reads Markdown files from a directory.
type Client struct {
	Dir      string
	FactType string
}

// New creates a curated Markdown adapter.
func New(dir string) *Client {
	return &Client{Dir: dir, FactType: "builds"}
}

// ID identifies the adapter kind.
func (c *Client) ID() string { return "curated_markdown" }

// List returns relative paths to Markdown files.
func (c *Client) List(context.Context) ([]string, error) {
	var files []string
	err := filepath.WalkDir(c.Dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if strings.HasSuffix(strings.ToLower(entry.Name()), ".md") {
			rel, err := filepath.Rel(c.Dir, path)
			if err != nil {
				return err
			}
			files = append(files, rel)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("cannot list curated guidance: %w", err)
	}
	return files, nil
}

// RelatedPages returns every wiki page referenced by the guides' frontmatter.
// It lets the wiki adapter ingest pages that new guidance depends on.
func (c *Client) RelatedPages(ctx context.Context) ([]string, error) {
	files, err := c.List(ctx)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	var out []string
	for _, ref := range files {
		doc, err := c.Fetch(ctx, ref)
		if err != nil {
			return nil, err
		}
		for _, page := range doc.RelatedPages {
			page = strings.TrimSpace(page)
			key := strings.ToLower(strings.ReplaceAll(page, "_", " "))
			if page == "" || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, page)
		}
	}
	return out, nil
}

// Fetch reads one Markdown file.
func (c *Client) Fetch(_ context.Context, ref string) (source.Document, error) {
	path := filepath.Join(c.Dir, ref)
	data, err := os.ReadFile(path)
	if err != nil {
		return source.Document{}, fmt.Errorf("cannot read curated file: %w", err)
	}
	content := string(data)
	content = strings.ReplaceAll(content, "\r\n", "\n")
	meta, body, err := frontmatter(content)
	if err != nil {
		return source.Document{}, fmt.Errorf("cannot parse curated frontmatter: %w", err)
	}

	title := strings.TrimSpace(meta.Title)
	if title == "" {
		title = firstHeading(body)
	}
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(ref), filepath.Ext(ref))
	}

	factType := strings.TrimSpace(meta.FactType)
	if factType == "" {
		factType = c.FactType
	}
	publishedAt := nodeString(meta.ReviewedAt)
	if publishedAt == "" {
		publishedAt = nodeString(meta.Date)
	}

	sum := sha256.Sum256(data)
	return source.Document{
		ExternalID:   filepath.ToSlash(ref),
		URL:          strings.TrimSpace(meta.URL),
		Title:        title,
		Revision:     hex.EncodeToString(sum[:8]),
		FactType:     factType,
		Patch:        nodeString(meta.Patch),
		PublishedAt:  publishedAt,
		Audience:     strings.TrimSpace(meta.Audience),
		Priority:     meta.Priority,
		Build:        meta.Build,
		Credit:       strings.TrimSpace(meta.Credit),
		RelatedPages: meta.RelatedPages,
		Sections:     markdownSections(body),
	}, nil
}

type frontmatterMeta struct {
	Title        string    `yaml:"title"`
	Audience     string    `yaml:"audience"`
	Patch        yaml.Node `yaml:"patch"`
	ReviewedAt   yaml.Node `yaml:"reviewed_at"`
	Date         yaml.Node `yaml:"date"`
	FactType     string    `yaml:"fact_type"`
	Priority     int       `yaml:"priority"`
	Build        bool      `yaml:"build"`
	Credit       string    `yaml:"credit"`
	URL          string    `yaml:"url"`
	RelatedPages []string  `yaml:"related_pages"`
}

func frontmatter(content string) (frontmatterMeta, string, error) {
	var meta frontmatterMeta
	if !strings.HasPrefix(content, "---\n") {
		return meta, content, nil
	}
	rest := content[len("---\n"):]
	end := strings.Index(rest, "\n---\n")
	if end < 0 {
		return meta, content, nil
	}
	header := rest[:end]
	body := rest[end+len("\n---\n"):]
	if err := yaml.Unmarshal([]byte(header), &meta); err != nil {
		return frontmatterMeta{}, "", err
	}
	return meta, body, nil
}

func nodeString(node yaml.Node) string {
	return strings.TrimSpace(node.Value)
}

func firstHeading(body string) string {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "# "))
		}
	}
	return ""
}

func markdownSections(body string) []source.Section {
	var sections []source.Section
	var path []string
	var buf strings.Builder

	flush := func() {
		text := strings.TrimSpace(buf.String())
		buf.Reset()
		if len([]rune(text)) < 40 {
			return
		}
		heading := strings.Join(path, " > ")
		if heading == "" {
			heading = "Overview"
		}
		sections = append(sections, source.Section{Heading: heading, Text: text})
	}

	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "### "):
			flush()
			heading := strings.TrimSpace(strings.TrimPrefix(trimmed, "### "))
			if len(path) == 0 {
				path = []string{"Overview"}
			}
			if len(path) == 1 {
				path = append(path, heading)
			} else {
				path[1] = heading
				path = path[:2]
			}
		case strings.HasPrefix(trimmed, "## "):
			flush()
			heading := strings.TrimSpace(strings.TrimPrefix(trimmed, "## "))
			path = []string{heading}
		case strings.HasPrefix(trimmed, "# "):
			// The document title is stored separately.
		default:
			buf.WriteString(line)
			buf.WriteByte('\n')
		}
	}
	flush()
	return sections
}
