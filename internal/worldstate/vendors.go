package worldstate

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	defaultVendorTitle = "Module:Vendors/data"
	maxVendorOfferings = 60
	maxCandidates      = 15
	maxLiveInventory   = 60
)

// PageSource returns the wikitext and revision of a wiki page.
type PageSource func(ctx context.Context, title string) (content, revision string, err error)

// CatalogClient fetches and caches the wiki vendor catalog.
type CatalogClient struct {
	PageSource PageSource
	Title      string
	TTL        time.Duration
	MaxStale   time.Duration

	mu        sync.Mutex
	catalog   *Catalog
	fetchedAt time.Time
}

// NewCatalogClient creates a catalog client.
func NewCatalogClient(source PageSource, ttl time.Duration) *CatalogClient {
	if ttl <= 0 {
		ttl = 6 * time.Hour
	}
	return &CatalogClient{
		PageSource: source,
		Title:      defaultVendorTitle,
		TTL:        ttl,
		MaxStale:   24 * time.Hour,
	}
}

// Warm fetches the catalog ahead of the first question.
func (c *CatalogClient) Warm(ctx context.Context) error {
	_, _, err := c.Get(ctx, time.Now())
	return err
}

// Get returns the cached catalog, fetching it when the TTL expires. On an
// upstream or parse error it returns a stale catalog when one is available.
func (c *CatalogClient) Get(ctx context.Context, now time.Time) (*Catalog, bool, error) {
	if c == nil || c.PageSource == nil {
		return nil, false, errors.New("vendor catalog is not configured")
	}
	if now.IsZero() {
		now = time.Now()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.catalog != nil && now.Sub(c.fetchedAt) < c.TTL {
		return c.catalog, false, nil
	}

	catalog, err := c.fetch(ctx, now)
	if err != nil {
		if c.catalog != nil && now.Sub(c.fetchedAt) < c.MaxStale {
			return c.catalog, true, nil
		}
		return nil, false, err
	}
	c.catalog = catalog
	c.fetchedAt = now
	return catalog, false, nil
}

func (c *CatalogClient) fetch(ctx context.Context, now time.Time) (*Catalog, error) {
	content, revision, err := c.PageSource(ctx, c.Title)
	if err != nil {
		return nil, fmt.Errorf("cannot fetch vendor catalog: %w", err)
	}
	value, err := parseLuaTable(content)
	if err != nil {
		return nil, fmt.Errorf("cannot parse vendor catalog: %w", err)
	}
	catalog, err := decodeCatalog(value, revision, now)
	if err != nil {
		return nil, fmt.Errorf("cannot decode vendor catalog: %w", err)
	}
	return catalog, nil
}

// Service combines the vendor catalog with live world state.
type Service struct {
	Catalog     *CatalogClient
	State       *StateClient
	WikiBaseURL string
}

// NewService creates a live world-state service.
func NewService(wikiBaseURL string, catalog *CatalogClient, state *StateClient) *Service {
	return &Service{Catalog: catalog, State: state, WikiBaseURL: wikiBaseURL}
}

// VendorResult is one vendor catalog answer.
type VendorResult struct {
	Name         string            `json:"name,omitempty"`
	URL          string            `json:"url,omitempty"`
	Currency     []string          `json:"currency,omitempty"`
	Ranks        map[string]string `json:"ranks,omitempty"`
	Kind         string            `json:"kind,omitempty"`
	Availability string            `json:"availability,omitempty"`
	Offerings    []Offering        `json:"offerings,omitempty"`
	Total        int               `json:"total,omitempty"`
	Returned     int               `json:"returned,omitempty"`
	Rotation     *Rotation         `json:"rotation,omitempty"`
	Live         *LiveVendor       `json:"live,omitempty"`
	Candidates   []string          `json:"candidates,omitempty"`
	Note         string            `json:"note,omitempty"`
	Revision     string            `json:"revision,omitempty"`
	FetchedAt    string            `json:"fetched_at,omitempty"`
	Stale        bool              `json:"stale,omitempty"`
}

// LiveVendor is a scheduled vendor's current window or stock.
type LiveVendor struct {
	Character      string     `json:"character,omitempty"`
	Location       string     `json:"location,omitempty"`
	Active         bool       `json:"active"`
	StartsAt       string     `json:"starts_at,omitempty"`
	EndsAt         string     `json:"ends_at,omitempty"`
	TimeLeft       string     `json:"time_left,omitempty"`
	Inventory      []LiveItem `json:"inventory,omitempty"`
	InventoryTotal int        `json:"inventory_total,omitempty"`
	Deal           *LiveDeal  `json:"deal,omitempty"`
	Note           string     `json:"note,omitempty"`
}

// LiveItem is one item in a live vendor's stock.
type LiveItem struct {
	Name    string `json:"name"`
	Ducats  int    `json:"ducats,omitempty"`
	Credits int    `json:"credits,omitempty"`
}

// LiveDeal is Darvo's current daily deal.
type LiveDeal struct {
	Item          string `json:"item"`
	OriginalPrice int    `json:"original_price,omitempty"`
	SalePrice     int    `json:"sale_price,omitempty"`
	Discount      int    `json:"discount,omitempty"`
	Remaining     int    `json:"remaining,omitempty"`
	EndsAt        string `json:"ends_at,omitempty"`
	TimeLeft      string `json:"time_left,omitempty"`
}

// Vendor answers a vendor lookup.
func (s *Service) Vendor(ctx context.Context, vendor, item, platform string, now time.Time) (VendorResult, error) {
	if s == nil {
		return VendorResult{}, errors.New("vendor lookup is not available")
	}
	vendor = strings.TrimSpace(vendor)
	if vendor == "" {
		return VendorResult{}, errors.New("vendor is required")
	}
	if now.IsZero() {
		now = time.Now()
	}

	normalized := normalizeName(vendor)
	if isLiveOnlyVendor(normalized) {
		if s.State == nil {
			return VendorResult{}, errors.New("live vendor stock is not available")
		}
		live, err := s.State.LiveVendor(ctx, vendor, platform, now)
		if err != nil {
			return VendorResult{}, err
		}
		name := live.Character
		if name == "" {
			name = vendor
		}
		result := VendorResult{
			Name:         name,
			URL:          wikiURL(s.WikiBaseURL, name),
			Kind:         "live",
			Availability: "live",
			Live:         live,
			FetchedAt:    formatTime(now),
		}
		if live.Deal != nil {
			result.Note = "Darvo's daily deal is live. The price is in platinum."
		}
		return result, nil
	}

	if s.Catalog == nil {
		return VendorResult{}, errors.New("vendor catalog is not available")
	}
	catalog, stale, err := s.Catalog.Get(ctx, now)
	if err != nil {
		return VendorResult{}, err
	}
	selected, candidates := catalog.Lookup(vendor)
	if selected == nil {
		names := append(candidates, "Baro Ki'Teer", "Darvo")
		return VendorResult{
			Candidates: limitNames(uniqueNames(names), maxCandidates),
			Note:       "No vendor matched. Pick one of these names.",
			Revision:   catalog.Revision,
			FetchedAt:  formatTime(catalog.FetchedAt),
			Stale:      stale,
		}, nil
	}

	result := VendorResult{
		Name:         selected.Name,
		URL:          wikiURL(s.WikiBaseURL, selected.Link),
		Currency:     selected.Currency,
		Ranks:        selected.Ranks,
		Kind:         selected.Kind,
		Availability: selected.Availability,
		Rotation:     rotationFor(selected, now),
		Revision:     catalog.Revision,
		FetchedAt:    formatTime(catalog.FetchedAt),
		Stale:        stale,
	}

	offerings, itemCandidates := selected.FindOffering(item)
	result.Total = len(offerings)
	if strings.TrimSpace(item) != "" && len(offerings) == 0 {
		result.Candidates = itemCandidates
		result.Note = "No offering matched that item. Pick one of these names."
		result.Total = len(selected.Offerings)
	} else {
		if len(offerings) > maxVendorOfferings {
			offerings = offerings[:maxVendorOfferings]
		}
		result.Offerings = offerings
		result.Returned = len(offerings)
	}

	if normalizeName(selected.Name) == "varzia" && s.State != nil {
		live, err := s.State.LiveVendor(ctx, "Varzia", platform, now)
		if err != nil {
			result.Note = joinNote(result.Note, "Live presence is unavailable right now.")
		} else {
			result.Live = live
		}
	}
	if selected.Availability == "event" {
		result.Note = joinNote(result.Note, "Event vendor. The catalog does not mean the event is live.")
	}
	return result, nil
}

// WorldState answers a live world-state topic.
func (s *Service) WorldState(ctx context.Context, topic, query, platform string, now time.Time) (StateResult, error) {
	if s == nil || s.State == nil {
		return StateResult{}, errors.New("world state is not available")
	}
	result, err := s.State.WorldState(ctx, topic, query, platform, now)
	if err != nil || s.Catalog == nil {
		return result, err
	}
	switch normalizeTopic(topic) {
	case "void_trader":
		result.Note = joinNote(result.Note, "Call get_vendor for Baro Ki'Teer to read his inventory.")
	case "varzia":
		result.Note = joinNote(result.Note, "Call get_vendor for Varzia to read her catalog.")
	}
	return result, nil
}

func isLiveOnlyVendor(normalized string) bool {
	switch normalized {
	case "baro", "barokiteer", "voidtrader", "darvo":
		return true
	default:
		return false
	}
}

func liveVoidTrader(trader stateVoidTrader, now time.Time) *LiveVendor {
	if strings.TrimSpace(trader.Character) == "" {
		return &LiveVendor{Active: false, Note: "No scheduled visit."}
	}
	active := windowActive(trader.Activation, trader.Expiry, now)
	live := &LiveVendor{
		Character: trader.Character,
		Location:  trader.Location,
		Active:    active,
		StartsAt:  formatTime(parseTime(trader.Activation)),
		EndsAt:    formatTime(parseTime(trader.Expiry)),
		TimeLeft:  traderTimeLeft(trader, now),
	}
	if !active {
		live.Note = "Not here now."
		return live
	}
	for _, item := range trader.Inventory {
		if strings.TrimSpace(item.Item) == "" {
			continue
		}
		live.Inventory = append(live.Inventory, LiveItem{
			Name:    item.Item,
			Ducats:  item.Ducats,
			Credits: item.Credits,
		})
		if len(live.Inventory) >= maxLiveInventory {
			break
		}
	}
	live.InventoryTotal = len(trader.Inventory)
	if len(live.Inventory) == 0 {
		live.Note = "Inventory is not published yet."
	}
	return live
}

func liveDarvo(deals []stateDailyDeal, now time.Time) *LiveVendor {
	deal := firstActiveDeal(deals, now)
	if deal == nil {
		return &LiveVendor{Character: "Darvo", Active: false, Note: "No daily deal is active."}
	}
	expiry := parseTime(deal.Expiry)
	remaining := deal.Total - deal.Sold
	if remaining < 0 {
		remaining = 0
	}
	live := &LiveVendor{
		Character: "Darvo",
		Location:  "Market",
		Active:    true,
		EndsAt:    formatTime(expiry),
		TimeLeft:  timeLeft(now, expiry),
		Deal: &LiveDeal{
			Item:          deal.Item,
			OriginalPrice: deal.OriginalPrice,
			SalePrice:     deal.SalePrice,
			Discount:      deal.Discount,
			Remaining:     remaining,
			EndsAt:        formatTime(expiry),
			TimeLeft:      timeLeft(now, expiry),
		},
	}
	return live
}

func uniqueNames(names []string) []string {
	seen := make(map[string]bool, len(names))
	out := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func limitNames(names []string, max int) []string {
	if max > 0 && len(names) > max {
		return names[:max]
	}
	return names
}

func joinNote(existing, extra string) string {
	if strings.TrimSpace(existing) == "" {
		return extra
	}
	return existing + " " + extra
}
