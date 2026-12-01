// Package price reads live prices from warframe.market.
package price

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	defaultBaseURL = "https://api.warframe.market"
	defaultSiteURL = "https://warframe.market"
	defaultJinaURL = "https://r.jina.ai/"
	defaultUA      = "SherpaBot/0.1 (Discord game guide)"
)

// Result is one live price lookup.
type Result struct {
	Item       string   `json:"item"`
	Slug       string   `json:"slug"`
	URL        string   `json:"url"`
	Platform   string   `json:"platform"`
	Crossplay  bool     `json:"crossplay"`
	LowestSell *int     `json:"lowest_sell,omitempty"`
	HighestBuy *int     `json:"highest_buy,omitempty"`
	SellCount  int      `json:"sell_count"`
	BuyCount   int      `json:"buy_count"`
	FetchedAt  string   `json:"fetched_at"`
	Candidates []string `json:"candidates,omitempty"`
}

// Client looks up live item prices.
type Client interface {
	Price(ctx context.Context, item, platform string) (Result, error)
}

type item struct {
	Slug string
	Name string
}

type cachedPrice struct {
	Result Result
	At     time.Time
}

type marketOrder struct {
	Platinum int  `json:"platinum"`
	Visible  bool `json:"visible"`
	User     struct {
		Status string `json:"status"`
	} `json:"user"`
}

type topOrdersResponse struct {
	Data struct {
		Sell []marketOrder `json:"sell"`
		Buy  []marketOrder `json:"buy"`
	} `json:"data"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// WarframeMarket calls the public warframe.market API.
type WarframeMarket struct {
	BaseURL      string
	SiteURL      string
	UserAgent    string
	ProxyURL     string
	JinaURL      string
	JinaFallback bool
	HTTP         *http.Client
	CacheTTL     time.Duration
	ItemsTTL     time.Duration
	MinSpacing   time.Duration

	itemsMu sync.Mutex
	items   map[string]item
	itemsAt time.Time

	cacheMu sync.Mutex
	prices  map[string]cachedPrice

	requestMu   sync.Mutex
	lastRequest time.Time
}

// NewWarframeMarket creates a market client. Empty URLs use the public defaults.
func NewWarframeMarket(baseURL, siteURL, userAgent string, cacheTTL time.Duration) *WarframeMarket {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultBaseURL
	}
	if strings.TrimSpace(siteURL) == "" {
		siteURL = defaultSiteURL
	}
	if strings.TrimSpace(userAgent) == "" {
		userAgent = defaultUA
	}
	if cacheTTL <= 0 {
		cacheTTL = 60 * time.Second
	}
	return &WarframeMarket{
		BaseURL:    strings.TrimRight(baseURL, "/"),
		SiteURL:    strings.TrimRight(siteURL, "/"),
		UserAgent:  userAgent,
		JinaURL:    defaultJinaURL,
		HTTP:       &http.Client{Timeout: 15 * time.Second},
		CacheTTL:   cacheTTL,
		ItemsTTL:   24 * time.Hour,
		MinSpacing: 350 * time.Millisecond,
		items:      make(map[string]item),
		prices:     make(map[string]cachedPrice),
	}
}

// Price returns the lowest online sell and highest online buy for an item.
func (c *WarframeMarket) Price(ctx context.Context, itemName, platform string) (Result, error) {
	platform, err := normalizePlatform(platform)
	if err != nil {
		return Result{}, err
	}

	result, directErr := c.directPrice(ctx, itemName, platform)
	if directErr == nil {
		return result, nil
	}
	if c.JinaFallback && platform == "pc" {
		fallback, fallbackErr := c.jinaPrice(ctx, itemName, platform)
		if fallbackErr == nil {
			return fallback, nil
		}
		return Result{}, fmt.Errorf("direct lookup failed: %v; fallback failed: %w", directErr, fallbackErr)
	}
	return Result{}, directErr
}

func (c *WarframeMarket) directPrice(ctx context.Context, itemName, platform string) (Result, error) {
	found, candidates, err := c.resolveItem(ctx, itemName)
	if err != nil {
		return Result{}, err
	}
	if len(candidates) > 0 {
		return Result{
			Item:       itemName,
			Platform:   platform,
			Crossplay:  true,
			Candidates: candidates,
			FetchedAt:  time.Now().UTC().Format(time.RFC3339),
		}, nil
	}

	key := platform + ":" + found.Slug
	c.cacheMu.Lock()
	cached, ok := c.prices[key]
	c.cacheMu.Unlock()
	if ok && time.Since(cached.At) < c.CacheTTL {
		return cached.Result, nil
	}

	result, err := c.fetchTop(ctx, found, platform)
	if err != nil {
		return Result{}, err
	}
	c.cacheMu.Lock()
	c.prices[key] = cachedPrice{Result: result, At: time.Now()}
	c.cacheMu.Unlock()
	return result, nil
}

func (c *WarframeMarket) jinaPrice(ctx context.Context, itemName, platform string) (Result, error) {
	var lastErr error
	for _, slug := range marketSlugCandidates(itemName) {
		key := "jina:" + platform + ":" + slug
		c.cacheMu.Lock()
		cached, ok := c.prices[key]
		c.cacheMu.Unlock()
		if ok && time.Since(cached.At) < c.CacheTTL {
			return cached.Result, nil
		}

		response, err := c.jinaTop(ctx, slug)
		if err != nil {
			lastErr = err
			continue
		}
		result := c.resultFromTop(response, displayName(slug), slug, platform)
		c.cacheMu.Lock()
		c.prices[key] = cachedPrice{Result: result, At: time.Now()}
		c.cacheMu.Unlock()
		return result, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no tradeable item matches %q", itemName)
	}
	return Result{}, lastErr
}

func (c *WarframeMarket) resolveItem(ctx context.Context, name string) (item, []string, error) {
	items, err := c.loadItems(ctx)
	if err != nil {
		return item{}, nil, err
	}
	key := normalizeName(name)
	if key == "" {
		return item{}, nil, fmt.Errorf("item name is empty")
	}
	if found, ok := items[key]; ok {
		return found, nil, nil
	}
	if found, ok := items[key+" set"]; ok {
		return found, nil, nil
	}

	var matches []item
	for normalized, found := range items {
		if strings.Contains(normalized, key) || strings.Contains(key, normalized) {
			matches = append(matches, found)
		}
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].Name < matches[j].Name })
	switch len(matches) {
	case 0:
		return item{}, nil, fmt.Errorf("no tradeable item matches %q", name)
	case 1:
		return matches[0], nil, nil
	default:
		seen := make(map[string]bool, len(matches))
		candidates := make([]string, 0, 5)
		for _, match := range matches {
			if seen[match.Name] {
				continue
			}
			seen[match.Name] = true
			candidates = append(candidates, match.Name)
			if len(candidates) >= 5 {
				break
			}
		}
		return item{}, candidates, nil
	}
}

func (c *WarframeMarket) loadItems(ctx context.Context) (map[string]item, error) {
	c.itemsMu.Lock()
	defer c.itemsMu.Unlock()
	if len(c.items) > 0 && time.Since(c.itemsAt) < c.ItemsTTL {
		return c.items, nil
	}

	var response struct {
		Data []struct {
			Slug string `json:"slug"`
			I18n struct {
				En struct {
					Name string `json:"name"`
				} `json:"en"`
			} `json:"i18n"`
		} `json:"data"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := c.getJSON(ctx, "/v2/items", &response); err != nil {
		return nil, err
	}
	if response.Error != nil {
		return nil, fmt.Errorf("warframe.market items: %s", response.Error.Message)
	}
	if len(response.Data) == 0 {
		return nil, fmt.Errorf("warframe.market returned an empty item list")
	}

	items := make(map[string]item, len(response.Data))
	for _, entry := range response.Data {
		name := strings.TrimSpace(entry.I18n.En.Name)
		slug := strings.TrimSpace(entry.Slug)
		if name == "" || slug == "" {
			continue
		}
		items[normalizeName(name)] = item{Slug: slug, Name: name}
	}
	c.items = items
	c.itemsAt = time.Now()
	return items, nil
}

func (c *WarframeMarket) fetchTop(ctx context.Context, found item, platform string) (Result, error) {
	endpoint := "/v2/orders/item/" + url.PathEscape(found.Slug) + "/top"
	var response topOrdersResponse
	if err := c.getJSON(ctx, endpoint, &response, map[string]string{
		"Platform":  platform,
		"Crossplay": "true",
		"Language":  "en",
	}); err != nil {
		return Result{}, err
	}
	if response.Error != nil {
		return Result{}, fmt.Errorf("warframe.market orders: %s", response.Error.Message)
	}
	return c.resultFromTop(response, found.Name, found.Slug, platform), nil
}

func (c *WarframeMarket) resultFromTop(response topOrdersResponse, name, slug, platform string) Result {
	var sells, buys []int
	for _, order := range response.Data.Sell {
		if order.Visible && online(order.User.Status) {
			sells = append(sells, order.Platinum)
		}
	}
	for _, order := range response.Data.Buy {
		if order.Visible && online(order.User.Status) {
			buys = append(buys, order.Platinum)
		}
	}

	result := Result{
		Item:      name,
		Slug:      slug,
		URL:       c.SiteURL + "/items/" + slug,
		Platform:  platform,
		Crossplay: true,
		SellCount: len(sells),
		BuyCount:  len(buys),
		FetchedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if len(sells) > 0 {
		value := minInt(sells)
		result.LowestSell = &value
	}
	if len(buys) > 0 {
		value := maxInt(buys)
		result.HighestBuy = &value
	}
	return result
}

func (c *WarframeMarket) jinaTop(ctx context.Context, slug string) (topOrdersResponse, error) {
	if err := c.wait(ctx); err != nil {
		return topOrdersResponse{}, err
	}
	target := c.BaseURL + "/v2/orders/item/" + url.PathEscape(slug) + "/top"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.JinaURL+target, nil)
	if err != nil {
		return topOrdersResponse{}, fmt.Errorf("cannot create fallback request: %w", err)
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "text/plain")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return topOrdersResponse{}, fmt.Errorf("fallback request failed: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return topOrdersResponse{}, fmt.Errorf("cannot read fallback response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return topOrdersResponse{}, fmt.Errorf("fallback returned status %d", resp.StatusCode)
	}
	const marker = "Markdown Content:"
	index := strings.Index(string(data), marker)
	if index < 0 {
		return topOrdersResponse{}, fmt.Errorf("fallback response has no content")
	}
	payload := strings.TrimSpace(string(data)[index+len(marker):])
	payload = strings.TrimPrefix(payload, "```json")
	payload = strings.TrimPrefix(payload, "```")
	payload = strings.TrimSuffix(payload, "```")
	payload = strings.TrimSpace(payload)
	var response topOrdersResponse
	if err := json.Unmarshal([]byte(payload), &response); err != nil {
		return topOrdersResponse{}, fmt.Errorf("cannot decode fallback response: %w", err)
	}
	if response.Error != nil {
		return topOrdersResponse{}, fmt.Errorf("fallback market error: %s", response.Error.Message)
	}
	return response, nil
}

func (c *WarframeMarket) getJSON(ctx context.Context, path string, destination any, headers ...map[string]string) error {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
		}
		retry, err := c.doJSON(ctx, path, destination, headers...)
		if err == nil {
			return nil
		}
		lastErr = err
		if !retry {
			break
		}
	}
	return lastErr
}

func (c *WarframeMarket) doJSON(ctx context.Context, path string, destination any, headers ...map[string]string) (bool, error) {
	if err := c.wait(ctx); err != nil {
		return false, err
	}
	requestURL := c.BaseURL + path
	if c.ProxyURL != "" {
		requestURL = c.ProxyURL + "?url=" + url.QueryEscape(requestURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return false, fmt.Errorf("cannot create market request: %w", err)
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")
	for _, group := range headers {
		for key, value := range group {
			req.Header.Set(key, value)
		}
	}

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return true, fmt.Errorf("market request failed: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return true, fmt.Errorf("cannot read market response: %w", err)
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= http.StatusInternalServerError {
		return true, fmt.Errorf("market returned status %d: %s", resp.StatusCode, truncate(string(data), 200))
	}
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("market returned status %d: %s", resp.StatusCode, truncate(string(data), 200))
	}
	if err := json.Unmarshal(data, destination); err != nil {
		return false, fmt.Errorf("cannot decode market response: %w", err)
	}
	return false, nil
}

func (c *WarframeMarket) wait(ctx context.Context) error {
	c.requestMu.Lock()
	defer c.requestMu.Unlock()
	if !c.lastRequest.IsZero() {
		delay := c.MinSpacing - time.Since(c.lastRequest)
		if delay > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
		}
	}
	c.lastRequest = time.Now()
	return nil
}

func (c *WarframeMarket) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func normalizePlatform(platform string) (string, error) {
	platform = strings.ToLower(strings.TrimSpace(platform))
	if platform == "" {
		return "pc", nil
	}
	switch platform {
	case "pc", "ps4", "xbox", "switch", "mobile":
		return platform, nil
	default:
		return "", fmt.Errorf("unsupported platform %q", platform)
	}
}

var nameReplacer = strings.NewReplacer(
	"'", "", "’", "", "-", " ", "_", " ", ".", "", ",", "", ":", "", "(", " ", ")", " ",
)

func normalizeName(name string) string {
	name = strings.ToLower(name)
	name = nameReplacer.Replace(name)
	return strings.Join(strings.Fields(name), " ")
}

func slugify(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	name = strings.ReplaceAll(name, "&", " and ")
	name = nameReplacer.Replace(name)
	return strings.Trim(strings.Join(strings.Fields(name), "_"), "_")
}

func marketSlugCandidates(name string) []string {
	base := slugify(name)
	if base == "" {
		return nil
	}
	if strings.HasSuffix(base, "_set") {
		return []string{base}
	}
	components := []string{
		"_blueprint", "_chassis", "_systems", "_neuroptics",
		"_barrel", "_receiver", "_stock", "_handle", "_blade", "_gauntlet",
		"_link", "_disc", "_ornament", "_hilt", "_grip", "_string",
		"_upper_limb", "_lower_limb", "_carapace", "_cerebrum", "_harness", "_wings",
	}
	for _, suffix := range components {
		if strings.HasSuffix(base, suffix) {
			return []string{base}
		}
	}
	return []string{base + "_set", base}
}

func displayName(slug string) string {
	setName := strings.HasSuffix(slug, "_set")
	base := strings.TrimSuffix(slug, "_set")
	parts := strings.Split(base, "_")
	for i, part := range parts {
		if part == "" || part == "and" {
			continue
		}
		parts[i] = strings.ToUpper(part[:1]) + part[1:]
	}
	name := strings.Join(parts, " ")
	if setName {
		name += " Set"
	}
	return name
}

func online(status string) bool {
	return status == "online" || status == "ingame"
}

func minInt(values []int) int {
	value := values[0]
	for _, candidate := range values[1:] {
		if candidate < value {
			value = candidate
		}
	}
	return value
}

func maxInt(values []int) int {
	value := values[0]
	for _, candidate := range values[1:] {
		if candidate > value {
			value = candidate
		}
	}
	return value
}

func truncate(text string, max int) string {
	text = strings.TrimSpace(text)
	if max <= 0 || len(text) <= max {
		return text
	}
	return text[:max] + "..."
}
