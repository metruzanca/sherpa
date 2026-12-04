package worldstate

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

// formatTime renders a UTC timestamp for tool output.
func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// parseTime reads an API timestamp. It accepts fractional seconds and returns
// the zero time for placeholders the API uses for missing data.
func parseTime(value string) time.Time {
	value = strings.TrimSpace(value)
	if value == "" || strings.HasPrefix(value, "+") {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.UTC()
		}
	}
	return time.Time{}
}

// timeLeft renders the remaining time until end. It returns an empty string for
// a missing end and "expired" for a past one.
func timeLeft(now, end time.Time) string {
	if end.IsZero() {
		return ""
	}
	remaining := end.Sub(now)
	if remaining <= 0 {
		return "expired"
	}
	days := int(remaining / (24 * time.Hour))
	remaining -= time.Duration(days) * 24 * time.Hour
	hours := int(remaining / time.Hour)
	remaining -= time.Duration(hours) * time.Hour
	minutes := int(remaining / time.Minute)
	seconds := int((remaining - time.Duration(minutes)*time.Minute) / time.Second)

	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh", days, hours)
	case hours > 0:
		return fmt.Sprintf("%dh %dm", hours, minutes)
	case minutes > 0:
		return fmt.Sprintf("%dm", minutes)
	default:
		return fmt.Sprintf("%ds", seconds)
	}
}

// wikiURL builds a wiki link from a vendor Link field, including an anchor.
func wikiURL(baseURL, link string) string {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = "https://wiki.warframe.com"
	}
	link = strings.TrimSpace(link)
	if link == "" {
		return baseURL
	}
	page, anchor, hasAnchor := strings.Cut(link, "#")
	page = strings.ReplaceAll(strings.TrimSpace(page), " ", "_")
	escaped := url.PathEscape(page)
	escaped = strings.ReplaceAll(escaped, "%2F", "/")
	out := baseURL + "/w/" + escaped
	if hasAnchor && strings.TrimSpace(anchor) != "" {
		out += "#" + url.PathEscape(strings.TrimSpace(anchor))
	}
	return out
}
