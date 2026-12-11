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
)

const (
	changeBatchSize = 500
	maxChangePages  = 200
	pageInfoBatch   = 50
)

// Change is one RecentChanges event.
type Change struct {
	Title     string
	Type      string
	LogType   string
	LogAction string
	Target    string
	Timestamp time.Time
	RCID      int64
}

// ChangeCursor marks the last processed RecentChanges event.
type ChangeCursor struct {
	Timestamp time.Time
	RCID      int64
}

// String encodes the cursor for the checkpoint table.
func (c ChangeCursor) String() string {
	if c.Timestamp.IsZero() {
		return ""
	}
	return c.Timestamp.UTC().Format(time.RFC3339) + "|" + strconv.FormatInt(c.RCID, 10)
}

// ParseChangeCursor decodes a stored cursor. An invalid value is ignored.
func ParseChangeCursor(raw string) (ChangeCursor, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ChangeCursor{}, false
	}
	parts := strings.SplitN(raw, "|", 2)
	if len(parts) != 2 {
		return ChangeCursor{}, false
	}
	timestamp, err := time.Parse(time.RFC3339, strings.TrimSpace(parts[0]))
	if err != nil {
		return ChangeCursor{}, false
	}
	rcid, err := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
	if err != nil || rcid < 0 {
		return ChangeCursor{}, false
	}
	return ChangeCursor{Timestamp: timestamp.UTC(), RCID: rcid}, true
}

// After reports whether c is newer than other, using the revision id to break
// same-second ties.
func (c ChangeCursor) After(other ChangeCursor) bool {
	if c.Timestamp.After(other.Timestamp) {
		return true
	}
	return c.Timestamp.Equal(other.Timestamp) && c.RCID > other.RCID
}

// PageInfo is the classification data for one candidate page.
type PageInfo struct {
	Title      string
	Missing    bool
	Redirect   bool
	Length     int
	Categories []string
}

type recentChangesResponse struct {
	Continue struct {
		RCContinue string `json:"rccontinue"`
	} `json:"continue"`
	Query struct {
		RecentChanges []struct {
			Type      string `json:"type"`
			Title     string `json:"title"`
			Timestamp string `json:"timestamp"`
			RCID      int64  `json:"rcid"`
			LogType   string `json:"logtype"`
			LogAction string `json:"logaction"`
			LogParams struct {
				TargetTitle string `json:"target_title"`
			} `json:"logparams"`
		} `json:"recentchanges"`
	} `json:"query"`
	Error *struct {
		Code string `json:"code"`
		Info string `json:"info"`
	} `json:"error"`
}

// RecentChanges returns main-namespace changes after since and up to until.
// When newOnly is set, edits are omitted and only new pages and log events are
// returned, which keeps the first backfill small.
func (c *Client) RecentChanges(ctx context.Context, since ChangeCursor, until time.Time, newOnly bool) ([]Change, ChangeCursor, error) {
	if since.Timestamp.IsZero() {
		since = ChangeCursor{Timestamp: time.Now().UTC().Add(-24 * time.Hour)}
	}
	if until.IsZero() {
		until = time.Now().UTC()
	}
	types := "new|edit|log"
	if newOnly {
		types = "new|log"
	}

	var changes []Change
	var cursor ChangeCursor
	continuation := ""
	for page := 0; page < maxChangePages; page++ {
		params := url.Values{
			"action":        {"query"},
			"list":          {"recentchanges"},
			"rcnamespace":   {"0"},
			"rcdir":         {"newer"},
			"rcstart":       {since.Timestamp.UTC().Format(time.RFC3339)},
			"rcend":         {until.UTC().Format(time.RFC3339)},
			"rclimit":       {strconv.Itoa(changeBatchSize)},
			"rctype":        {types},
			"rcprop":        {"title|timestamp|ids|loginfo"},
			"format":        {"json"},
			"formatversion": {"2"},
			"maxlag":        {"5"},
		}
		if continuation != "" {
			params.Set("rccontinue", continuation)
		}
		parsed, err := c.recentChangesPage(ctx, params)
		if err != nil {
			return nil, ChangeCursor{}, err
		}
		for _, event := range parsed.Query.RecentChanges {
			title := strings.TrimSpace(event.Title)
			if title == "" {
				continue
			}
			if event.Type == "log" && event.LogType != "move" && event.LogType != "delete" {
				continue
			}
			timestamp, err := time.Parse(time.RFC3339, event.Timestamp)
			if err != nil {
				continue
			}
			change := Change{
				Title:     title,
				Type:      event.Type,
				LogType:   event.LogType,
				LogAction: event.LogAction,
				Timestamp: timestamp.UTC(),
				RCID:      event.RCID,
			}
			if event.Type == "log" && event.LogType == "move" {
				change.Target = strings.TrimSpace(event.LogParams.TargetTitle)
			}
			eventCursor := ChangeCursor{Timestamp: change.Timestamp, RCID: change.RCID}
			if !eventCursor.After(since) {
				continue
			}
			changes = append(changes, change)
			if eventCursor.After(cursor) {
				cursor = eventCursor
			}
		}
		if parsed.Continue.RCContinue == "" {
			return changes, cursor, nil
		}
		continuation = parsed.Continue.RCContinue
	}
	return nil, ChangeCursor{}, fmt.Errorf("recent changes exceeded %d pages", maxChangePages)
}

func (c *Client) recentChangesPage(ctx context.Context, params url.Values) (recentChangesResponse, error) {
	endpoint := c.BaseURL + "/api.php?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return recentChangesResponse{}, fmt.Errorf("cannot create recent changes request: %w", err)
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return recentChangesResponse{}, fmt.Errorf("recent changes request failed: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return recentChangesResponse{}, fmt.Errorf("cannot read recent changes response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return recentChangesResponse{}, fmt.Errorf("recent changes returned status %d: %s", resp.StatusCode, truncate(string(data), 200))
	}
	var parsed recentChangesResponse
	if err := json.Unmarshal(data, &parsed); err != nil {
		return recentChangesResponse{}, fmt.Errorf("cannot decode recent changes response: %w", err)
	}
	if parsed.Error != nil {
		return recentChangesResponse{}, fmt.Errorf("recent changes error %s: %s", parsed.Error.Code, parsed.Error.Info)
	}
	return parsed, nil
}

type pageInfoResponse struct {
	Query struct {
		Pages []struct {
			Title      string `json:"title"`
			Missing    bool   `json:"missing"`
			Redirect   bool   `json:"redirect"`
			Length     int    `json:"length"`
			Categories []struct {
				Title string `json:"title"`
			} `json:"categories"`
		} `json:"pages"`
	} `json:"query"`
	Error *struct {
		Code string `json:"code"`
		Info string `json:"info"`
	} `json:"error"`
}

// PageInfo returns redirect, length, and category data for candidate titles.
// Titles are batched because MediaWiki caps a titles query at 50.
func (c *Client) PageInfo(ctx context.Context, titles []string) (map[string]PageInfo, error) {
	out := make(map[string]PageInfo, len(titles))
	unique := uniqueRefs(titles)
	for start := 0; start < len(unique); start += pageInfoBatch {
		end := start + pageInfoBatch
		if end > len(unique) {
			end = len(unique)
		}
		batch := unique[start:end]
		params := url.Values{
			"action":        {"query"},
			"prop":          {"info|categories"},
			"titles":        {strings.Join(batch, "|")},
			"cllimit":       {"max"},
			"format":        {"json"},
			"formatversion": {"2"},
			"maxlag":        {"5"},
		}
		endpoint := c.BaseURL + "/api.php?" + params.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, fmt.Errorf("cannot create page info request: %w", err)
		}
		req.Header.Set("User-Agent", c.UserAgent)
		req.Header.Set("Accept", "application/json")

		resp, err := c.httpClient().Do(req)
		if err != nil {
			return nil, fmt.Errorf("page info request failed: %w", err)
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("cannot read page info response: %w", readErr)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("page info returned status %d: %s", resp.StatusCode, truncate(string(data), 200))
		}
		var parsed pageInfoResponse
		if err := json.Unmarshal(data, &parsed); err != nil {
			return nil, fmt.Errorf("cannot decode page info response: %w", err)
		}
		if parsed.Error != nil {
			return nil, fmt.Errorf("page info error %s: %s", parsed.Error.Code, parsed.Error.Info)
		}

		pages := make(map[string]PageInfo, len(parsed.Query.Pages))
		for _, page := range parsed.Query.Pages {
			info := PageInfo{
				Title:    page.Title,
				Missing:  page.Missing,
				Redirect: page.Redirect,
				Length:   page.Length,
			}
			for _, category := range page.Categories {
				name := strings.TrimSpace(category.Title)
				name = strings.TrimPrefix(name, "Category:")
				name = strings.TrimSpace(name)
				if name != "" {
					info.Categories = append(info.Categories, normalizePage(name))
				}
			}
			pages[normalizePage(page.Title)] = info
		}
		for _, title := range batch {
			if info, ok := pages[normalizePage(title)]; ok {
				out[normalizePage(title)] = info
			}
		}
	}
	return out, nil
}
