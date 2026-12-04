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
)

type pageSourceResponse struct {
	Query struct {
		Pages []struct {
			Title     string `json:"title"`
			Missing   bool   `json:"missing"`
			Revisions []struct {
				RevID   int    `json:"revid"`
				Content string `json:"content"`
				Slots   struct {
					Main struct {
						Content string `json:"content"`
					} `json:"main"`
				} `json:"slots"`
			} `json:"revisions"`
		} `json:"pages"`
	} `json:"query"`
	Error *struct {
		Code string `json:"code"`
		Info string `json:"info"`
	} `json:"error"`
}

// PageSource returns a page's current wikitext and revision. It is used for
// data modules that are not ingested as documents.
func (c *Client) PageSource(ctx context.Context, title string) (string, string, error) {
	params := url.Values{
		"action":        {"query"},
		"prop":          {"revisions"},
		"titles":        {title},
		"rvprop":        {"ids|content"},
		"rvslots":       {"main"},
		"redirects":     {"1"},
		"format":        {"json"},
		"formatversion": {"2"},
	}
	endpoint := c.BaseURL + "/api.php?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", "", fmt.Errorf("cannot create page source request: %w", err)
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return "", "", fmt.Errorf("page source request failed: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return "", "", fmt.Errorf("cannot read page source response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("page source returned status %d: %s", resp.StatusCode, truncate(string(data), 200))
	}

	var parsed pageSourceResponse
	if err := json.Unmarshal(data, &parsed); err != nil {
		return "", "", fmt.Errorf("cannot decode page source response: %w", err)
	}
	if parsed.Error != nil {
		return "", "", fmt.Errorf("page source error %s: %s", parsed.Error.Code, parsed.Error.Info)
	}
	if len(parsed.Query.Pages) == 0 {
		return "", "", fmt.Errorf("page %q was not returned", title)
	}
	page := parsed.Query.Pages[0]
	if page.Missing {
		return "", "", fmt.Errorf("page %q does not exist", title)
	}
	if len(page.Revisions) == 0 {
		return "", "", fmt.Errorf("page %q has no revisions", title)
	}
	revision := page.Revisions[0]
	content := revision.Slots.Main.Content
	if strings.TrimSpace(content) == "" {
		content = revision.Content
	}
	if strings.TrimSpace(content) == "" {
		return "", "", fmt.Errorf("page %q has no content", title)
	}
	return content, strconv.Itoa(revision.RevID), nil
}
