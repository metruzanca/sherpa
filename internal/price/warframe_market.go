// Package price reads live prices from warframe.market.
package price

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultBaseURL = "https://api.warframe.market"
	defaultSiteURL = "https://warframe.market"
	defaultUA      = "SherpaBot/0.1 (Discord game guide)"
	topOrderCount  = 5
)

// Orders is one side of the market: sell listings or buy offers.
type Orders struct {
	Best    *int     `json:"best,omitempty"`    // lowest sell or highest buy
	Average *float64 `json:"average,omitempty"` // average of the top five
	Prices  []int    `json:"prices,omitempty"`
	Count   int      `json:"count"`
}

// Variant is the buy and sell side at one rank.
type Variant struct {
	Rank          *int     `json:"rank,omitempty"`
	Sell          Orders   `json:"sell"`
	Buy           Orders   `json:"buy"`
	Spread        *int     `json:"spread,omitempty"`
	SpreadPercent *float64 `json:"spread_percent,omitempty"`
}

// Result is one live price lookup. Sell orders are the normal market price.
// Buy orders are the lower instant-sale offers, mostly from flippers.
type Result struct {
	Item       string    `json:"item"`
	Slug       string    `json:"slug"`
	URL        string    `json:"url"`
	Platform   string    `json:"platform"`
	Crossplay  bool      `json:"crossplay"`
	Variants   []Variant `json:"variants,omitempty"`
	FetchedAt  string    `json:"fetched_at"`
	Candidates []string  `json:"candidates,omitempty"`
}

// Client looks up live item prices and market activity.
type Client interface {
	Price(ctx context.Context, item, platform string, rank *int) (Result, error)
	Activity(ctx context.Context, platform string, limit int) (ActivityResult, error)
	History(ctx context.Context, item, platform string, rank *int) (HistoryResult, error)
}

type item struct {
	ID      string
	Slug    string
	Name    string
	MaxRank *int
}

type catalog struct {
	byName map[string]item
	byID   map[string]item
}

type cachedVariant struct {
	Variant Variant
	At      time.Time
}

type marketOrder struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Platinum  int    `json:"platinum"`
	Quantity  int    `json:"quantity"`
	Rank      *int   `json:"rank"`
	Visible   bool   `json:"visible"`
	ItemID    string `json:"itemId"`
	CreatedAt string `json:"createdAt"`
	User      struct {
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
	BaseURL     string
	SiteURL     string
	UserAgent   string
	ProxyURL    string
	ForceIPv6   bool
	HTTP        *http.Client
	CacheTTL    time.Duration
	ItemsTTL    time.Duration
	StatsTTL    time.Duration
	ActivityTTL time.Duration
	MinSpacing  time.Duration

	itemsMu sync.Mutex
	catalog catalog
	itemsAt time.Time

	cacheMu sync.Mutex
	prices  map[string]cachedVariant

	statsMu sync.Mutex
	stats   map[string]cachedStatistics

	activityMu sync.Mutex
	activity   map[string]cachedActivity

	requestMu   sync.Mutex
	lastRequest time.Time

	ipv6Once sync.Once
	ipv6HTTP *http.Client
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
		BaseURL:     strings.TrimRight(baseURL, "/"),
		SiteURL:     strings.TrimRight(siteURL, "/"),
		UserAgent:   userAgent,
		HTTP:        &http.Client{Timeout: 15 * time.Second},
		CacheTTL:    cacheTTL,
		ItemsTTL:    24 * time.Hour,
		StatsTTL:    10 * time.Minute,
		ActivityTTL: 10 * time.Minute,
		MinSpacing:  350 * time.Millisecond,
		catalog:     catalog{byName: make(map[string]item), byID: make(map[string]item)},
		prices:      make(map[string]cachedVariant),
		stats:       make(map[string]cachedStatistics),
		activity:    make(map[string]cachedActivity),
	}
}

// Price returns the live sell and buy side for an item. Sell orders are the
// normal market price. Buy orders are the lower instant-sale offers. A ranked
// item with no rank returns rank 0 and max rank.
func (c *WarframeMarket) Price(ctx context.Context, itemName, platform string, rank *int) (Result, error) {
	platform, err := normalizePlatform(platform)
	if err != nil {
		return Result{}, err
	}

	cat, err := c.loadCatalog(ctx)
	if err != nil {
		return Result{}, err
	}
	found, candidates, err := resolveItem(cat, itemName)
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
	if rank != nil {
		if found.MaxRank == nil {
			rank = nil
		} else if *rank < 0 || *rank > *found.MaxRank {
			return Result{}, fmt.Errorf("rank %d is out of range for %s", *rank, found.Name)
		}
	}

	ranks := priceRanks(found, rank)
	variants := make([]Variant, 0, len(ranks))
	for _, r := range ranks {
		variant, err := c.variant(ctx, found, platform, r)
		if err != nil {
			return Result{}, err
		}
		variants = append(variants, variant)
	}
	return Result{
		Item:      found.Name,
		Slug:      found.Slug,
		URL:       c.SiteURL + "/items/" + found.Slug,
		Platform:  platform,
		Crossplay: true,
		Variants:  variants,
		FetchedAt: time.Now().UTC().Format(time.RFC3339),
	}, nil
}

// Warm loads the item catalogue in the background.
func (c *WarframeMarket) Warm(ctx context.Context) {
	_, _ = c.loadCatalog(ctx)
}

func (c *WarframeMarket) variant(ctx context.Context, found item, platform string, rank *int) (Variant, error) {
	key := platform + ":" + found.Slug + ":" + rankKey(rank)
	c.cacheMu.Lock()
	cached, ok := c.prices[key]
	c.cacheMu.Unlock()
	if ok && time.Since(cached.At) < c.CacheTTL {
		return cached.Variant, nil
	}

	variant, err := c.fetchVariant(ctx, found, platform, rank)
	if err != nil {
		return Variant{}, err
	}
	c.cacheMu.Lock()
	c.prices[key] = cachedVariant{Variant: variant, At: time.Now()}
	c.cacheMu.Unlock()
	return variant, nil
}

func (c *WarframeMarket) fetchVariant(ctx context.Context, found item, platform string, rank *int) (Variant, error) {
	endpoint := "/v2/orders/item/" + url.PathEscape(found.Slug) + "/top"
	if rank != nil {
		endpoint += "?rank=" + strconv.Itoa(*rank)
	}
	var response topOrdersResponse
	if err := c.getJSON(ctx, endpoint, &response, map[string]string{
		"Platform":  platform,
		"Crossplay": "true",
		"Language":  "en",
	}); err != nil {
		return Variant{}, err
	}
	if response.Error != nil {
		return Variant{}, fmt.Errorf("warframe.market orders: %s", response.Error.Message)
	}
	return variantFromTop(response, rank), nil
}

func variantFromTop(response topOrdersResponse, rank *int) Variant {
	sell := summarizeSell(response.Data.Sell)
	buy := summarizeBuy(response.Data.Buy)
	variant := Variant{Rank: rank, Sell: sell, Buy: buy}
	if sell.Best != nil && buy.Best != nil {
		spread := *sell.Best - *buy.Best
		variant.Spread = &spread
		if *sell.Best > 0 {
			percent := math.Round(float64(spread)/float64(*sell.Best)*1000) / 10
			variant.SpreadPercent = &percent
		}
	}
	return variant
}

func summarizeSell(orders []marketOrder) Orders {
	prices := make([]int, 0, len(orders))
	for _, order := range orders {
		if order.Visible && online(order.User.Status) {
			prices = append(prices, order.Platinum)
		}
	}
	sort.Ints(prices)
	if len(prices) > topOrderCount {
		prices = prices[:topOrderCount]
	}
	return summarize(prices)
}

func summarizeBuy(orders []marketOrder) Orders {
	prices := make([]int, 0, len(orders))
	for _, order := range orders {
		if order.Visible && online(order.User.Status) {
			prices = append(prices, order.Platinum)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(prices)))
	if len(prices) > topOrderCount {
		prices = prices[:topOrderCount]
	}
	return summarize(prices)
}

func summarize(prices []int) Orders {
	orders := Orders{Prices: prices, Count: len(prices)}
	if len(prices) == 0 {
		return orders
	}
	best := prices[0]
	orders.Best = &best
	sum := 0
	for _, price := range prices {
		sum += price
	}
	average := math.Round(float64(sum)/float64(len(prices))*10) / 10
	orders.Average = &average
	return orders
}

func priceRanks(found item, rank *int) []*int {
	if rank != nil {
		return []*int{rank}
	}
	if found.MaxRank != nil && *found.MaxRank > 0 {
		zero := 0
		max := *found.MaxRank
		return []*int{&zero, &max}
	}
	return []*int{nil}
}

func rankKey(rank *int) string {
	if rank == nil {
		return "all"
	}
	return strconv.Itoa(*rank)
}

func resolveItem(cat catalog, name string) (item, []string, error) {
	key := normalizeName(name)
	if key == "" {
		return item{}, nil, fmt.Errorf("item name is empty")
	}
	if found, ok := cat.byName[key]; ok {
		return found, nil, nil
	}
	if found, ok := cat.byName[key+" set"]; ok {
		return found, nil, nil
	}

	var matches []item
	for normalized, found := range cat.byName {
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

func (c *WarframeMarket) loadCatalog(ctx context.Context) (catalog, error) {
	c.itemsMu.Lock()
	defer c.itemsMu.Unlock()
	if len(c.catalog.byName) > 0 && time.Since(c.itemsAt) < c.ItemsTTL {
		return c.catalog, nil
	}

	var response struct {
		Data []struct {
			ID      string `json:"id"`
			Slug    string `json:"slug"`
			MaxRank *int   `json:"maxRank"`
			I18n    struct {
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
		return catalog{}, err
	}
	if response.Error != nil {
		return catalog{}, fmt.Errorf("warframe.market items: %s", response.Error.Message)
	}
	if len(response.Data) == 0 {
		return catalog{}, fmt.Errorf("warframe.market returned an empty item list")
	}

	byName := make(map[string]item, len(response.Data))
	byID := make(map[string]item, len(response.Data))
	for _, entry := range response.Data {
		name := strings.TrimSpace(entry.I18n.En.Name)
		slug := strings.TrimSpace(entry.Slug)
		if name == "" || slug == "" {
			continue
		}
		found := item{ID: entry.ID, Slug: slug, Name: name, MaxRank: entry.MaxRank}
		byName[normalizeName(name)] = found
		if entry.ID != "" {
			byID[entry.ID] = found
		}
	}
	c.catalog = catalog{byName: byName, byID: byID}
	c.itemsAt = time.Now()
	return c.catalog, nil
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

	client := c.httpClient()
	if c.ProxyURL == "" && c.ForceIPv6 {
		client = c.ipv6Client()
	}

	resp, err := client.Do(req)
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

func (c *WarframeMarket) ipv6Client() *http.Client {
	c.ipv6Once.Do(func() {
		dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
		transport := &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				return dialer.DialContext(ctx, "tcp6", address)
			},
			TLSHandshakeTimeout: 10 * time.Second,
		}
		c.ipv6HTTP = &http.Client{Transport: transport, Timeout: 15 * time.Second}
	})
	return c.ipv6HTTP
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

func online(status string) bool {
	return status == "online" || status == "ingame"
}

func truncate(text string, max int) string {
	text = strings.TrimSpace(text)
	if max <= 0 || len(text) <= max {
		return text
	}
	return text[:max] + "..."
}
