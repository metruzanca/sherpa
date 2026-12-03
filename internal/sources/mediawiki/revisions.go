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

	"github.com/metruzanca/sherpa/internal/source"
)

const revisionBatchSize = 50

type revisionResponse struct {
	Continue struct {
		Continue   string `json:"continue"`
		RVContinue string `json:"rvcontinue"`
	} `json:"continue"`
	Query struct {
		Normalized []struct {
			From string `json:"from"`
			To   string `json:"to"`
		} `json:"normalized"`
		Redirects []struct {
			From string `json:"from"`
			To   string `json:"to"`
		} `json:"redirects"`
		Pages []struct {
			PageID    int    `json:"pageid"`
			Title     string `json:"title"`
			Missing   bool   `json:"missing"`
			Revisions []struct {
				RevID int `json:"revid"`
			} `json:"revisions"`
		} `json:"pages"`
	} `json:"query"`
	Error *struct {
		Code string `json:"code"`
		Info string `json:"info"`
	} `json:"error"`
}

// Revisions returns current page revisions in batches. The returned map is
// keyed by the original ref strings passed in.
func (c *Client) Revisions(ctx context.Context, refs []string) (map[string]source.PageRevision, error) {
	out := make(map[string]source.PageRevision, len(refs))
	unique := uniqueRefs(refs)
	for start := 0; start < len(unique); start += revisionBatchSize {
		end := start + revisionBatchSize
		if end > len(unique) {
			end = len(unique)
		}
		if err := c.revisionBatch(ctx, unique[start:end], out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (c *Client) revisionBatch(ctx context.Context, refs []string, out map[string]source.PageRevision) error {
	if len(refs) == 0 {
		return nil
	}
	// MediaWiki rejects rvlimit when titles supplies multiple pages. The
	// default still returns one current revision per page.
	params := url.Values{
		"action":        {"query"},
		"prop":          {"revisions"},
		"rvprop":        {"ids|timestamp"},
		"titles":        {strings.Join(refs, "|")},
		"redirects":     {"1"},
		"format":        {"json"},
		"formatversion": {"2"},
		"maxlag":        {"5"},
	}
	endpoint := c.BaseURL + "/api.php?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("cannot create revision request: %w", err)
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("revision request failed: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("cannot read revision response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("revision request returned status %d: %s", resp.StatusCode, truncate(string(data), 200))
	}

	var parsed revisionResponse
	if err := json.Unmarshal(data, &parsed); err != nil {
		return fmt.Errorf("cannot decode revision response: %w", err)
	}
	if parsed.Error != nil {
		return fmt.Errorf("revision error %s: %s", parsed.Error.Code, parsed.Error.Info)
	}

	redirects := make(map[string]string, len(parsed.Query.Normalized)+len(parsed.Query.Redirects))
	for _, item := range parsed.Query.Normalized {
		redirects[normalizePage(item.From)] = normalizePage(item.To)
	}
	for _, item := range parsed.Query.Redirects {
		redirects[normalizePage(item.From)] = normalizePage(item.To)
	}

	pages := make(map[string]source.PageRevision, len(parsed.Query.Pages))
	for _, page := range parsed.Query.Pages {
		if page.Missing || page.PageID == 0 {
			pages[normalizePage(page.Title)] = source.PageRevision{
				Title:   page.Title,
				Missing: true,
			}
			continue
		}
		if len(page.Revisions) == 0 {
			continue
		}
		revision := page.Revisions[0].RevID
		if revision == 0 {
			continue
		}
		pages[normalizePage(page.Title)] = source.PageRevision{
			ExternalID: strconv.Itoa(page.PageID),
			Revision:   strconv.Itoa(revision),
			Title:      page.Title,
		}
	}

	for _, ref := range refs {
		key := followRedirects(normalizePage(ref), redirects)
		if page, ok := pages[key]; ok {
			out[ref] = page
		}
	}
	return nil
}

func uniqueRefs(refs []string) []string {
	seen := make(map[string]bool, len(refs))
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		ref = strings.TrimSpace(ref)
		if ref == "" || seen[ref] {
			continue
		}
		seen[ref] = true
		out = append(out, ref)
	}
	return out
}

func followRedirects(key string, redirects map[string]string) string {
	for i := 0; i < 10; i++ {
		next, ok := redirects[key]
		if !ok || next == "" || next == key {
			return key
		}
		key = next
	}
	return key
}
