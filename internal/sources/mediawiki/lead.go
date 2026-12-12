package mediawiki

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

type leadResponse struct {
	Query struct {
		Pages []struct {
			Title     string `json:"title"`
			Missing   bool   `json:"missing"`
			Revisions []struct {
				Slots struct {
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

// LeadContent returns the lead-section wikitext for each title. New pages often
// have no templatelinks row yet, so the raw lead is the reliable template
// signal. rvsection=0 keeps the response small.
func (c *Client) LeadContent(ctx context.Context, titles []string) (map[string]string, error) {
	out := make(map[string]string, len(titles))
	unique := uniqueRefs(titles)
	for start := 0; start < len(unique); start += pageInfoBatch {
		end := start + pageInfoBatch
		if end > len(unique) {
			end = len(unique)
		}
		batch := unique[start:end]
		params := url.Values{
			"action":        {"query"},
			"prop":          {"revisions"},
			"rvprop":        {"content"},
			"rvslots":       {"main"},
			"rvsection":     {"0"},
			"titles":        {strings.Join(batch, "|")},
			"format":        {"json"},
			"formatversion": {"2"},
			"maxlag":        {"5"},
		}
		endpoint := c.BaseURL + "/api.php?" + params.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, fmt.Errorf("cannot create lead content request: %w", err)
		}
		req.Header.Set("User-Agent", c.UserAgent)
		req.Header.Set("Accept", "application/json")

		resp, err := c.httpClient().Do(req)
		if err != nil {
			return nil, fmt.Errorf("lead content request failed: %w", err)
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("cannot read lead content response: %w", readErr)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("lead content returned status %d: %s", resp.StatusCode, truncate(string(data), 200))
		}
		var parsed leadResponse
		if err := json.Unmarshal(data, &parsed); err != nil {
			return nil, fmt.Errorf("cannot decode lead content response: %w", err)
		}
		if parsed.Error != nil {
			return nil, fmt.Errorf("lead content error %s: %s", parsed.Error.Code, parsed.Error.Info)
		}

		byNormalized := make(map[string]string, len(parsed.Query.Pages))
		for _, page := range parsed.Query.Pages {
			if page.Missing || len(page.Revisions) == 0 {
				continue
			}
			byNormalized[normalizePage(page.Title)] = page.Revisions[0].Slots.Main.Content
		}
		for _, title := range batch {
			if content, ok := byNormalized[normalizePage(title)]; ok {
				out[title] = content
			}
		}
	}
	return out, nil
}
