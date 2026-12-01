// Package mediawiki reads pages from a MediaWiki API.
package mediawiki

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/metruzanca/sherpa/internal/source"
)

const defaultUserAgent = "SherpaBot/0.1 (Discord game guide)"

// Client fetches MediaWiki pages.
type Client struct {
	BaseURL         string
	UserAgent       string
	SeedPages       []string
	FactTypes       map[string]string
	DefaultFactType string
	HTTP            *http.Client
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

// List returns the configured seed pages.
func (c *Client) List(context.Context) ([]string, error) {
	return c.SeedPages, nil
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
		ExternalID: externalID,
		URL:        pageURL(c.BaseURL, title),
		Title:      title,
		Revision:   strconv.Itoa(parsed.Parse.RevID),
		FactType:   c.factType(ref, title),
		Sections:   ExtractSections(parsed.Parse.Text),
	}, nil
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
