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
	"strings"
	"sync"
	"time"
)

const (
	defaultBaseURL  = "https://api.warframe.market"
	defaultSiteURL  = "https://warframe.market"
	defaultUA       = "SherpaBot/0.1 (Discord game guide)"
	topListingCount = 5
	maxCachedBooks  = 512
	bookCacheCutoff = time.Hour
)

// Listing is one order after bulk normalization. Platinum is the price for
// one trade, and PerTrade is how many items that trade covers.
type Listing struct {
	Platinum int     `json:"platinum"`
	PerTrade int     `json:"per_trade"`
	Unit     float64 `json:"unit_platinum"`
	Quantity int     `json:"quantity"`
}

// Orders is one side of the market: sell listings or buy offers.
type Orders struct {
	Best        *Listing `json:"best,omitempty"`
	Single      *Listing `json:"single,omitempty"`
	AverageUnit *float64 `json:"average_unit,omitempty"`
	Count       int      `json:"count"`
}

// Variant is the buy and sell side for one item state.
type Variant struct {
	Rank          *int     `json:"rank,omitempty"`
	Subtype       string   `json:"subtype,omitempty"`
	AmberStars    *int     `json:"amber_stars,omitempty"`
	CyanStars     *int     `json:"cyan_stars,omitempty"`
	Charges       *int     `json:"charges,omitempty"`
	Sell          Orders   `json:"sell"`
	Buy           Orders   `json:"buy"`
	Spread        *float64 `json:"spread,omitempty"`
	SpreadPercent *float64 `json:"spread_percent,omitempty"`
}

// Result is one live price lookup. Sell orders are the normal market price.
// Buy orders are the lower instant-sale offers, mostly from flippers.
type Result struct {
	Item         string    `json:"item"`
	Slug         string    `json:"slug"`
	URL          string    `json:"url"`
	Platform     string    `json:"platform"`
	Crossplay    bool      `json:"crossplay"`
	BulkTradable bool      `json:"bulk_tradable,omitempty"`
	Variants     []Variant `json:"variants,omitempty"`
	Note         string    `json:"note,omitempty"`
	FetchedAt    string    `json:"fetched_at"`
	Candidates   []string  `json:"candidates,omitempty"`
}

// Client looks up live item prices and market activity.
type Client interface {
	Price(ctx context.Context, item, platform string, filter VariantFilter) (Result, error)
	Activity(ctx context.Context, platform string, limit int) (ActivityResult, error)
	History(ctx context.Context, item, platform string, filter VariantFilter) (HistoryResult, error)
}

type item struct {
	ID            string
	Slug          string
	Name          string
	MaxRank       *int
	Subtypes      []string
	MaxAmberStars *int
	MaxCyanStars  *int
	BulkTradable  bool
}

type catalog struct {
	byName map[string]item
	byID   map[string]item
}

type marketOrder struct {
	ID         string `json:"id"`
	Type       string `json:"type"`
	Platinum   int    `json:"platinum"`
	Quantity   int    `json:"quantity"`
	PerTrade   int    `json:"perTrade"`
	Subtype    string `json:"subtype"`
	Rank       *int   `json:"rank"`
	Charges    *int   `json:"charges"`
	AmberStars *int   `json:"amberStars"`
	CyanStars  *int   `json:"cyanStars"`
	Visible    bool   `json:"visible"`
	ItemID     string `json:"itemId"`
	CreatedAt  string `json:"createdAt"`
	User       struct {
		Status string `json:"status"`
	} `json:"user"`
}

type orderBucket struct {
	key   variantKey
	sells []marketOrder
	buys  []marketOrder
}

type orderBook struct {
	buckets map[string]*orderBucket
}

type cachedBook struct {
	Book orderBook
	At   time.Time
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
	books   map[string]cachedBook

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
		books:       make(map[string]cachedBook),
		stats:       make(map[string]cachedStatistics),
		activity:    make(map[string]cachedActivity),
	}
}

// Price returns the live sell and buy side for an item. Sell orders are the
// normal market price. Buy orders are the lower instant-sale offers. Variants
// separate rank, subtype, sculpture stars, and charges.
func (c *WarframeMarket) Price(ctx context.Context, itemName, platform string, filter VariantFilter) (Result, error) {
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
	if err := validateFilter(found, filter); err != nil {
		return Result{}, err
	}

	book, err := c.book(ctx, found, platform)
	if err != nil {
		return Result{}, err
	}
	keys := candidateVariantKeys(found, filter)
	variants := make([]Variant, 0, len(keys))
	for _, key := range keys {
		bucket := book.buckets[key.String()]
		if bucket == nil || (len(bucket.sells) == 0 && len(bucket.buys) == 0) {
			continue
		}
		variants = append(variants, buildVariant(key, bucket))
		if len(variants) >= maxPriceVariants {
			break
		}
	}

	result := Result{
		Item:         found.Name,
		Slug:         found.Slug,
		URL:          c.SiteURL + "/items/" + found.Slug,
		Platform:     platform,
		Crossplay:    true,
		BulkTradable: found.BulkTradable,
		Variants:     variants,
		FetchedAt:    time.Now().UTC().Format(time.RFC3339),
	}
	if len(variants) == 0 {
		result.Variants = []Variant{buildVariant(keys[0], nil)}
		if filter.explicit() {
			result.Note = "No online or in-game orders for this variant."
		} else {
			result.Note = "No online or in-game orders for the default variants. Check another rank, subtype, or star count."
		}
	}
	return result, nil
}

// Warm loads the item catalogue in the background.
func (c *WarframeMarket) Warm(ctx context.Context) {
	_, _ = c.loadCatalog(ctx)
}

func (c *WarframeMarket) book(ctx context.Context, found item, platform string) (orderBook, error) {
	key := platform + ":" + found.Slug
	c.cacheMu.Lock()
	cached, ok := c.books[key]
	c.cacheMu.Unlock()
	if ok && time.Since(cached.At) < c.CacheTTL {
		return cached.Book, nil
	}

	var response struct {
		Data  []marketOrder `json:"data"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	endpoint := "/v2/orders/item/" + url.PathEscape(found.Slug)
	if err := c.getJSON(ctx, endpoint, &response, map[string]string{
		"Platform":  platform,
		"Crossplay": "true",
		"Language":  "en",
	}); err != nil {
		return orderBook{}, err
	}
	if response.Error != nil {
		return orderBook{}, fmt.Errorf("warframe.market orders: %s", response.Error.Message)
	}

	book := orderBook{buckets: make(map[string]*orderBucket)}
	for _, order := range response.Data {
		if !order.Visible || !online(order.User.Status) {
			continue
		}
		orderVariant := orderKey(order)
		bucket := book.buckets[orderVariant.String()]
		if bucket == nil {
			bucket = &orderBucket{key: orderVariant}
			book.buckets[orderVariant.String()] = bucket
		}
		switch order.Type {
		case "sell":
			bucket.sells = append(bucket.sells, order)
		case "buy":
			bucket.buys = append(bucket.buys, order)
		}
	}

	c.cacheMu.Lock()
	c.books[key] = cachedBook{Book: book, At: time.Now()}
	if len(c.books) > maxCachedBooks {
		cutoff := time.Now().Add(-bookCacheCutoff)
		for cachedKey, cached := range c.books {
			if cached.At.Before(cutoff) {
				delete(c.books, cachedKey)
			}
		}
	}
	c.cacheMu.Unlock()
	return book, nil
}

func buildVariant(key variantKey, bucket *orderBucket) Variant {
	var sells, buys []marketOrder
	if bucket != nil {
		sells, buys = bucket.sells, bucket.buys
	}
	variant := Variant{
		Rank:       key.rank,
		Subtype:    key.subtype,
		AmberStars: key.amber,
		CyanStars:  key.cyan,
		Charges:    key.charges,
		Sell:       summarizeSells(sells),
		Buy:        summarizeBuys(buys),
	}
	if variant.Sell.Best != nil && variant.Buy.Best != nil {
		spread := round2(variant.Sell.Best.Unit - variant.Buy.Best.Unit)
		variant.Spread = &spread
		if variant.Sell.Best.Unit > 0 {
			percent := round1(spread / variant.Sell.Best.Unit * 100)
			variant.SpreadPercent = &percent
		}
	}
	return variant
}

func summarizeSells(orders []marketOrder) Orders {
	listings := make([]Listing, 0, len(orders))
	for _, order := range orders {
		perTrade := perTradeOf(order)
		listings = append(listings, Listing{
			Platinum: order.Platinum,
			PerTrade: perTrade,
			Unit:     round2(float64(order.Platinum) / float64(perTrade)),
			Quantity: order.Quantity,
		})
	}
	sort.SliceStable(listings, func(i, j int) bool { return listings[i].Unit < listings[j].Unit })
	return summarizeListings(listings)
}

func summarizeBuys(orders []marketOrder) Orders {
	listings := make([]Listing, 0, len(orders))
	for _, order := range orders {
		perTrade := perTradeOf(order)
		listings = append(listings, Listing{
			Platinum: order.Platinum,
			PerTrade: perTrade,
			Unit:     round2(float64(order.Platinum) / float64(perTrade)),
			Quantity: order.Quantity,
		})
	}
	sort.SliceStable(listings, func(i, j int) bool { return listings[i].Unit > listings[j].Unit })
	return summarizeListings(listings)
}

func summarizeListings(listings []Listing) Orders {
	if len(listings) == 0 {
		return Orders{}
	}
	best := listings[0]
	orders := Orders{Best: &best, Count: len(listings)}
	if best.PerTrade > 1 {
		for _, listing := range listings {
			if listing.PerTrade == 1 {
				single := listing
				orders.Single = &single
				break
			}
		}
	}
	sameTrade := make([]Listing, 0, len(listings))
	for _, listing := range listings {
		if listing.PerTrade == best.PerTrade {
			sameTrade = append(sameTrade, listing)
		}
	}
	count := min(topListingCount, len(sameTrade))
	sum := 0.0
	for _, listing := range sameTrade[:count] {
		sum += listing.Unit
	}
	average := round2(sum / float64(count))
	orders.AverageUnit = &average
	return orders
}

func perTradeOf(order marketOrder) int {
	if order.PerTrade > 1 {
		return order.PerTrade
	}
	return 1
}

func round1(value float64) float64 {
	return math.Round(value*10) / 10
}

func round2(value float64) float64 {
	return math.Round(value*100) / 100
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
			ID            string   `json:"id"`
			Slug          string   `json:"slug"`
			MaxRank       *int     `json:"maxRank"`
			Subtypes      []string `json:"subtypes"`
			MaxAmberStars *int     `json:"maxAmberStars"`
			MaxCyanStars  *int     `json:"maxCyanStars"`
			BulkTradable  bool     `json:"bulkTradable"`
			I18n          struct {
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
		found := item{
			ID:            entry.ID,
			Slug:          slug,
			Name:          name,
			MaxRank:       entry.MaxRank,
			Subtypes:      entry.Subtypes,
			MaxAmberStars: entry.MaxAmberStars,
			MaxCyanStars:  entry.MaxCyanStars,
			BulkTradable:  entry.BulkTradable,
		}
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
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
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
