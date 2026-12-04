package price

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"
)

const (
	defaultActivityLimit = 8
	maxActivityLimit     = 12
	activityEnrichCount  = 12
)

// ActivityItem is one item in the recent market activity snapshot.
type ActivityItem struct {
	Item        string   `json:"item"`
	Slug        string   `json:"slug"`
	URL         string   `json:"url"`
	Listings    int      `json:"listings"`
	Sells       int      `json:"sells"`
	Buys        int      `json:"buys"`
	LowestSell  *int     `json:"lowest_sell,omitempty"`
	AverageSell *float64 `json:"average_sell,omitempty"`
	PerTrade    *int     `json:"per_trade,omitempty"`
	Variant     string   `json:"variant,omitempty"`
	Volume48h   *int     `json:"volume_48h,omitempty"`
}

// ActivityResult is a recent listing snapshot enriched with closed-trade volume.
type ActivityResult struct {
	Platform      string         `json:"platform"`
	OrdersScanned int            `json:"orders_scanned"`
	Note          string         `json:"note"`
	Items         []ActivityItem `json:"items"`
	FetchedAt     string         `json:"fetched_at"`
}

type cachedActivity struct {
	Result ActivityResult
	At     time.Time
}

type recentOrdersResponse struct {
	Data  []marketOrder `json:"data"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Activity ranks items from the latest visible listings, then enriches the top
// candidates with closed-trade volume. It is a snapshot, not a full scan.
func (c *WarframeMarket) Activity(ctx context.Context, platform string, limit int) (ActivityResult, error) {
	platform, err := normalizePlatform(platform)
	if err != nil {
		return ActivityResult{}, err
	}
	if limit <= 0 {
		limit = defaultActivityLimit
	}
	if limit > maxActivityLimit {
		limit = maxActivityLimit
	}

	c.activityMu.Lock()
	cached, ok := c.activity[platform]
	c.activityMu.Unlock()
	if ok && time.Since(cached.At) < c.ActivityTTL {
		return trimActivity(cached.Result, limit), nil
	}

	result, err := c.fetchActivity(ctx, platform)
	if err != nil {
		return ActivityResult{}, err
	}
	c.activityMu.Lock()
	c.activity[platform] = cachedActivity{Result: result, At: time.Now()}
	c.activityMu.Unlock()
	return trimActivity(result, limit), nil
}

type activityBucket struct {
	found      item
	listings   int
	sells      int
	buys       int
	key        string
	variant    string
	perTrade   int
	mixed      bool
	sellPrices []int
}

func (c *WarframeMarket) fetchActivity(ctx context.Context, platform string) (ActivityResult, error) {
	cat, err := c.loadCatalog(ctx)
	if err != nil {
		return ActivityResult{}, err
	}

	var response recentOrdersResponse
	if err := c.getJSON(ctx, "/v2/orders/recent", &response, map[string]string{
		"Platform":  platform,
		"Crossplay": "true",
		"Language":  "en",
	}); err != nil {
		return ActivityResult{}, err
	}
	if response.Error != nil {
		return ActivityResult{}, fmt.Errorf("warframe.market recent orders: %s", response.Error.Message)
	}

	buckets := make(map[string]*activityBucket)
	for _, order := range response.Data {
		if !order.Visible || !online(order.User.Status) {
			continue
		}
		found, ok := cat.byID[order.ItemID]
		if !ok {
			continue
		}
		bucket := buckets[order.ItemID]
		if bucket == nil {
			bucket = &activityBucket{found: found}
			buckets[order.ItemID] = bucket
		}
		bucket.listings++
		switch order.Type {
		case "sell":
			variant := orderKey(order)
			if bucket.sells == 0 {
				bucket.key = variant.String()
				bucket.variant = variantLabel(variant)
				bucket.perTrade = perTradeOf(order)
			} else if bucket.key != variant.String() || bucket.perTrade != perTradeOf(order) {
				bucket.mixed = true
			}
			bucket.sells++
			if order.Platinum > 0 {
				bucket.sellPrices = append(bucket.sellPrices, order.Platinum)
			}
		case "buy":
			bucket.buys++
		}
	}

	items := make([]ActivityItem, 0, len(buckets))
	for _, bucket := range buckets {
		entry := ActivityItem{
			Item:     bucket.found.Name,
			Slug:     bucket.found.Slug,
			URL:      c.SiteURL + "/items/" + bucket.found.Slug,
			Listings: bucket.listings,
			Sells:    bucket.sells,
			Buys:     bucket.buys,
		}
		if len(bucket.sellPrices) > 0 && !bucket.mixed {
			entry.Variant = bucket.variant
			entry.PerTrade = &bucket.perTrade
			sort.Ints(bucket.sellPrices)
			lowest := bucket.sellPrices[0]
			entry.LowestSell = &lowest
			sum := 0
			for _, price := range bucket.sellPrices {
				sum += price
			}
			average := math.Round(float64(sum)/float64(len(bucket.sellPrices))*10) / 10
			entry.AverageSell = &average
		}
		items = append(items, entry)
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].Listings != items[j].Listings {
			return items[i].Listings > items[j].Listings
		}
		return activityPrice(items[i]) > activityPrice(items[j])
	})
	if len(items) > activityEnrichCount {
		items = items[:activityEnrichCount]
	}

	for i := range items {
		if ctx.Err() != nil {
			break
		}
		volume, err := c.volume48h(ctx, items[i].Slug, platform)
		if err != nil {
			continue
		}
		items[i].Volume48h = &volume
	}

	sort.SliceStable(items, func(i, j int) bool {
		return activityVolume(items[i]) > activityVolume(items[j])
	})

	return ActivityResult{
		Platform:      platform,
		OrdersScanned: len(response.Data),
		Note:          "Ranked from a recent visible-listing snapshot, then by 48-hour closed-trade volume. Not a full market scan.",
		Items:         items,
		FetchedAt:     time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func trimActivity(result ActivityResult, limit int) ActivityResult {
	if len(result.Items) > limit {
		result.Items = result.Items[:limit]
	}
	return result
}

func activityPrice(entry ActivityItem) float64 {
	if entry.AverageSell == nil {
		return 0
	}
	return *entry.AverageSell
}

func activityVolume(entry ActivityItem) int {
	if entry.Volume48h == nil {
		return -1
	}
	return *entry.Volume48h
}
