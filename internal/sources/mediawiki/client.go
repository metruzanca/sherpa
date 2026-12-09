// Package mediawiki reads pages from a MediaWiki API.
package mediawiki

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/metruzanca/sherpa/internal/source"
)

const defaultUserAgent = "SherpaBot/0.1 (Discord game guide)"

// Client fetches MediaWiki pages.
type Client struct {
	BaseURL    string
	UserAgent  string
	SeedPages  []string
	Categories []string
	// RecursiveCategories are walked breadth-first into their subcategories.
	// Large parent categories such as Mods list most pages directly but keep
	// the newest ones only in a subcategory.
	RecursiveCategories []string
	MaxPages            int
	ExcludePatterns     []string
	TablePages          []string
	TabTables           map[string][]string
	FactTypes           map[string]string
	DefaultFactType     string
	HTTP                *http.Client
}

// New creates a MediaWiki client.
func New(baseURL, userAgent string, seedPages []string) *Client {
	if strings.TrimSpace(userAgent) == "" {
		userAgent = defaultUserAgent
	}
	return &Client{
		BaseURL:   strings.TrimRight(baseURL, "/"),
		UserAgent: userAgent,
		SeedPages: seedPages,
		HTTP:      &http.Client{Timeout: 60 * time.Second},
	}
}

// ID identifies the adapter kind.
func (c *Client) ID() string { return "mediawiki" }

// List returns seed pages plus pages discovered in configured categories.
func (c *Client) List(ctx context.Context) ([]string, error) {
	seen := make(map[string]bool)
	out := make([]string, 0, len(c.SeedPages))
	add := func(title string) {
		title = strings.TrimSpace(title)
		key := normalizePage(title)
		if title == "" || seen[key] || c.excluded(title) {
			return
		}
		seen[key] = true
		out = append(out, title)
	}

	for _, page := range c.SeedPages {
		add(page)
	}

	for _, category := range c.Categories {
		members, err := c.categoryMembers(ctx, category, 0)
		if err != nil {
			return nil, err
		}
		for _, title := range members {
			add(title)
			if c.MaxPages > 0 && len(out) >= c.MaxPages {
				return out[:c.MaxPages], nil
			}
		}
	}

	for _, category := range c.RecursiveCategories {
		queue := []categoryNode{{title: category}}
		visited := make(map[string]bool)
		for len(queue) > 0 {
			node := queue[0]
			queue = queue[1:]
			key := normalizePage(node.title)
			if visited[key] || (node.depth > 0 && strings.Contains(strings.ToLower(node.title), "archived")) {
				continue
			}
			visited[key] = true

			members, err := c.categoryMembers(ctx, node.title, 0)
			if err != nil {
				return nil, err
			}
			for _, title := range members {
				add(title)
				if c.MaxPages > 0 && len(out) >= c.MaxPages {
					return out[:c.MaxPages], nil
				}
			}
			if node.depth >= maxCategoryDepth {
				continue
			}
			subcategories, err := c.categoryMembers(ctx, node.title, 14)
			if err != nil {
				return nil, err
			}
			for _, title := range subcategories {
				queue = append(queue, categoryNode{title: title, depth: node.depth + 1})
			}
		}
	}

	if c.MaxPages > 0 && len(out) > c.MaxPages {
		out = out[:c.MaxPages]
	}
	return out, nil
}

// maxCategoryDepth bounds a recursive walk. Mods holds every page by the second
// level, and a deeper walk only adds pages that other categories already cover.
const maxCategoryDepth = 2

type categoryNode struct {
	title string
	depth int
}

func (c *Client) excluded(title string) bool {
	lower := strings.ToLower(title)
	for _, pattern := range c.ExcludePatterns {
		pattern = strings.ToLower(strings.TrimSpace(pattern))
		if pattern != "" && strings.Contains(lower, pattern) {
			return true
		}
	}
	return false
}

type categoryResponse struct {
	Continue struct {
		CMContinue string `json:"cmcontinue"`
	} `json:"continue"`
	Query struct {
		CategoryMembers []struct {
			Title string `json:"title"`
		} `json:"categorymembers"`
	} `json:"query"`
	Error *struct {
		Code string `json:"code"`
		Info string `json:"info"`
	} `json:"error"`
}

func (c *Client) categoryMembers(ctx context.Context, category string, namespace int) ([]string, error) {
	category = strings.TrimSpace(category)
	if category == "" {
		return nil, nil
	}
	if !strings.HasPrefix(category, "Category:") {
		category = "Category:" + category
	}

	var titles []string
	continuation := ""
	for {
		params := url.Values{
			"action":        {"query"},
			"list":          {"categorymembers"},
			"cmtitle":       {category},
			"cmlimit":       {"500"},
			"cmnamespace":   {strconv.Itoa(namespace)},
			"format":        {"json"},
			"formatversion": {"2"},
		}
		if continuation != "" {
			params.Set("cmcontinue", continuation)
		}
		endpoint := c.BaseURL + "/api.php?" + params.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, fmt.Errorf("cannot create category request: %w", err)
		}
		req.Header.Set("User-Agent", c.UserAgent)
		req.Header.Set("Accept", "application/json")

		resp, err := c.httpClient().Do(req)
		if err != nil {
			return nil, fmt.Errorf("category request failed: %w", err)
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("cannot read category response: %w", readErr)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("category %q returned status %d: %s", category, resp.StatusCode, truncate(string(data), 200))
		}

		var parsed categoryResponse
		if err := json.Unmarshal(data, &parsed); err != nil {
			return nil, fmt.Errorf("cannot decode category response: %w", err)
		}
		if parsed.Error != nil {
			return nil, fmt.Errorf("category %q error %s: %s", category, parsed.Error.Code, parsed.Error.Info)
		}
		for _, member := range parsed.Query.CategoryMembers {
			titles = append(titles, member.Title)
		}
		if parsed.Continue.CMContinue == "" {
			break
		}
		continuation = parsed.Continue.CMContinue
	}
	return titles, nil
}

type parseResponse struct {
	Parse struct {
		Title  string `json:"title"`
		PageID int    `json:"pageid"`
		RevID  int    `json:"revid"`
		Text   string `json:"text"`
	} `json:"parse"`
	Error *struct {
		Code string `json:"code"`
		Info string `json:"info"`
	} `json:"error"`
}

// Fetch reads one page and turns it into a Document.
func (c *Client) Fetch(ctx context.Context, ref string) (source.Document, error) {
	endpoint := c.BaseURL + "/api.php?action=parse&prop=text%7Crevid%7Cdisplaytitle&format=json&formatversion=2&redirects=1&page=" + url.QueryEscape(ref)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return source.Document{}, fmt.Errorf("cannot create wiki request: %w", err)
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return source.Document{}, fmt.Errorf("wiki request failed: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return source.Document{}, fmt.Errorf("cannot read wiki response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return source.Document{}, fmt.Errorf("wiki returned status %d: %s", resp.StatusCode, truncate(string(data), 200))
	}

	var parsed parseResponse
	if err := json.Unmarshal(data, &parsed); err != nil {
		return source.Document{}, fmt.Errorf("cannot decode wiki response: %w", err)
	}
	if parsed.Error != nil {
		return source.Document{}, fmt.Errorf("wiki error %s: %s", parsed.Error.Code, parsed.Error.Info)
	}
	if strings.TrimSpace(parsed.Parse.Text) == "" {
		return source.Document{}, fmt.Errorf("wiki page %q has no content", ref)
	}

	title := strings.TrimSpace(parsed.Parse.Title)
	if title == "" {
		title = ref
	}
	externalID := strconv.Itoa(parsed.Parse.PageID)
	if externalID == "0" {
		externalID = title
	}

	return source.Document{
		ExternalID:       externalID,
		URL:              pageURL(c.BaseURL, title),
		Title:            title,
		Revision:         strconv.Itoa(parsed.Parse.RevID),
		ExtractorVersion: c.ExtractorVersion(ref),
		FactType:         c.factType(ref, title),
		Archived:         archivedPage(parsed.Parse.Text),
		SupersededBy:     successorPage(parsed.Parse.Text),
		Sections: ExtractSectionsWithOptions(parsed.Parse.Text, ExtractOptions{
			TablesAsRecords: c.tablePage(ref, title),
			TabTables:       c.tabTables(ref, title),
		}),
	}, nil
}

// archivedMarker is the element the wiki's archived banner renders to. Pages
// carrying it are retired and must never become facts.
const archivedMarker = `id="archived"`

// archivedPage reports whether the rendered page shows the archived banner.
func archivedPage(pageHTML string) bool {
	return strings.Contains(pageHTML, archivedMarker) ||
		strings.Contains(pageHTML, `id='archived'`)
}

// successorPage reads the "Succeeded by" row of the succession banner. It
// returns the linked page title, or empty when the page states none.
func successorPage(pageHTML string) string {
	for _, marker := range []string{"Succeeded by", "Succeeded&nbsp;by"} {
		index := strings.Index(pageHTML, marker)
		if index < 0 {
			continue
		}
		window := pageHTML[index:]
		if len(window) > 2000 {
			window = window[:2000]
		}
		start := strings.Index(window, "<a ")
		if start < 0 {
			continue
		}
		link := window[start:]
		for _, attr := range []string{`title="`, `title='`} {
			pos := strings.Index(link, attr)
			if pos < 0 {
				continue
			}
			rest := link[pos+len(attr):]
			end := strings.IndexByte(rest, attr[len(attr)-1])
			if end < 0 {
				continue
			}
			if title := strings.TrimSpace(rest[:end]); title != "" {
				return title
			}
		}
	}
	return ""
}

// deprecatedCategory lists main-namespace pages the wiki has archived.
const deprecatedCategory = "Category:Archived"

// Deprecated returns the titles of pages in the wiki's archived category.
func (c *Client) Deprecated(ctx context.Context) ([]string, error) {
	endpoint := c.BaseURL + "/api.php?action=query&format=json&formatversion=2" +
		"&list=categorymembers&cmtitle=" + url.QueryEscape(deprecatedCategory) +
		"&cmnamespace=0&cmlimit=500"
	var titles []string
	for page := 0; page < 20; page++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, fmt.Errorf("cannot create archived category request: %w", err)
		}
		req.Header.Set("User-Agent", c.UserAgent)
		req.Header.Set("Accept", "application/json")

		resp, err := c.httpClient().Do(req)
		if err != nil {
			return nil, fmt.Errorf("archived category request failed: %w", err)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("cannot read archived category response: %w", err)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("archived category returned status %d", resp.StatusCode)
		}

		var parsed categoryMembersResponse
		if err := json.Unmarshal(data, &parsed); err != nil {
			return nil, fmt.Errorf("cannot decode archived category response: %w", err)
		}
		if parsed.Error != nil {
			return nil, fmt.Errorf("archived category error %s: %s", parsed.Error.Code, parsed.Error.Info)
		}
		for _, member := range parsed.Query.CategoryMembers {
			if title := strings.TrimSpace(member.Title); title != "" {
				titles = append(titles, title)
			}
		}
		if parsed.Continue == nil || strings.TrimSpace(parsed.Continue.CMContinue) == "" {
			break
		}
		endpoint = c.BaseURL + "/api.php?action=query&format=json&formatversion=2" +
			"&list=categorymembers&cmtitle=" + url.QueryEscape(deprecatedCategory) +
			"&cmnamespace=0&cmlimit=500&cmcontinue=" + url.QueryEscape(parsed.Continue.CMContinue)
	}
	return titles, nil
}

type categoryMembersResponse struct {
	Query struct {
		CategoryMembers []struct {
			Title string `json:"title"`
		} `json:"categorymembers"`
	} `json:"query"`
	Continue *struct {
		CMContinue string `json:"cmcontinue"`
	} `json:"continue"`
	Error *struct {
		Code string `json:"code"`
		Info string `json:"info"`
	} `json:"error"`
}

// Bump this when extraction output changes. Ingest compares it with the stored
// version so a parser change re-fetches pages even when the wiki revision is
// unchanged.
const extractorVersion = "mediawiki-1"

// ExtractorVersion names the extraction logic used for a page. Pages that opt
// into table records get a distinct version so a config change re-ingests them.
func (c *Client) ExtractorVersion(ref string) string {
	version := extractorVersion
	if c.tablePage(ref, ref) {
		version += "+tables"
	}
	if tabs := c.tabTables(ref, ref); len(tabs) > 0 {
		version += "+tablist:" + strings.Join(normalizeTabs(tabs), ",")
	}
	return version
}

// LegacyExtractorVersion matches documents ingested before extractor versions
// were stored. Table pages deliberately do not match, so they re-extract once.
func (c *Client) LegacyExtractorVersion() string {
	return extractorVersion
}

func (c *Client) tablePage(ref, title string) bool {
	for _, page := range c.TablePages {
		if samePage(page, ref) || samePage(page, title) {
			return true
		}
	}
	return false
}

func (c *Client) tabTables(ref, title string) []string {
	for page, tabs := range c.TabTables {
		if samePage(page, ref) || samePage(page, title) {
			return tabs
		}
	}
	return nil
}

// normalizeTabs makes the extractor version stable when only the config order
// or spacing changes.
func normalizeTabs(tabs []string) []string {
	out := make([]string, 0, len(tabs))
	for _, tab := range tabs {
		if key := normalizeTab(tab); key != "" {
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out
}

func samePage(a, b string) bool {
	return normalizePage(a) == normalizePage(b)
}

func normalizePage(title string) string {
	title = strings.ToLower(strings.TrimSpace(title))
	title = strings.ReplaceAll(title, "_", " ")
	return strings.Join(strings.Fields(title), " ")
}

func (c *Client) factType(ref, title string) string {
	if factType := c.FactTypes[ref]; factType != "" {
		return factType
	}
	if factType := c.FactTypes[title]; factType != "" {
		return factType
	}
	if c.DefaultFactType != "" {
		return c.DefaultFactType
	}
	return "mechanics"
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func pageURL(baseURL, title string) string {
	page := strings.ReplaceAll(title, " ", "_")
	escaped := url.PathEscape(page)
	escaped = strings.ReplaceAll(escaped, "%2F", "/")
	return baseURL + "/w/" + escaped
}

func truncate(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "..."
}
