package price

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"time"
)

// HistoryVariant is closed-trade history for one item state.
type HistoryVariant struct {
	Rank            *int     `json:"rank,omitempty"`
	Subtype         string   `json:"subtype,omitempty"`
	AmberStars      *int     `json:"amber_stars,omitempty"`
	CyanStars       *int     `json:"cyan_stars,omitempty"`
	Charges         *int     `json:"charges,omitempty"`
	Volume48h       int      `json:"volume_48h"`
	Volume90d       int      `json:"volume_90d"`
	Average48h      *float64 `json:"average_48h,omitempty"`
	LatestMedian    *float64 `json:"latest_median,omitempty"`
	MovingAverage   *float64 `json:"moving_average,omitempty"`
	Change7dPercent *float64 `json:"change_7d_percent,omitempty"`
	LastTrade       *float64 `json:"last_trade,omitempty"`
	LastTradeAt     string   `json:"last_trade_at,omitempty"`
}

// HistoryResult is closed-trade history for one item.
type HistoryResult struct {
	Item       string           `json:"item"`
	Slug       string           `json:"slug"`
	URL        string           `json:"url"`
	Platform   string           `json:"platform"`
	Variants   []HistoryVariant `json:"variants,omitempty"`
	Note       string           `json:"note,omitempty"`
	FetchedAt  string           `json:"fetched_at"`
	Candidates []string         `json:"candidates,omitempty"`
}

type statisticEntry struct {
	Datetime    string  `json:"datetime"`
	Volume      int     `json:"volume"`
	AvgPrice    float64 `json:"avg_price"`
	Median      float64 `json:"median"`
	MovingAvg   float64 `json:"moving_avg"`
	ClosedPrice float64 `json:"closed_price"`
	ModRank     *int    `json:"mod_rank"`
	Subtype     string  `json:"subtype"`
	AmberStars  *int    `json:"amber_stars"`
	CyanStars   *int    `json:"cyan_stars"`
	Charges     *int    `json:"charges"`
}

type statisticsResponse struct {
	Payload struct {
		Closed struct {
			Hours48 []statisticEntry `json:"48hours"`
			Days90  []statisticEntry `json:"90days"`
		} `json:"statistics_closed"`
	} `json:"payload"`
	Error json.RawMessage `json:"error"`
}

type variantStatistics struct {
	key     variantKey
	hours48 []statisticEntry
	days90  []statisticEntry
}

type statistics struct {
	variants []variantStatistics
	byKey    map[string]variantStatistics
}

type cachedStatistics struct {
	Stats statistics
	At    time.Time
}

// History returns closed-trade volume and price trend for an item. Variants
// separate rank, subtype, sculpture stars, and charges.
func (c *WarframeMarket) History(ctx context.Context, itemName, platform string, filter VariantFilter) (HistoryResult, error) {
	platform, err := normalizePlatform(platform)
	if err != nil {
		return HistoryResult{}, err
	}

	cat, err := c.loadCatalog(ctx)
	if err != nil {
		return HistoryResult{}, err
	}
	found, candidates, err := resolveItem(cat, itemName)
	if err != nil {
		return HistoryResult{}, err
	}
	if len(candidates) > 0 {
		return HistoryResult{
			Item:       itemName,
			Platform:   platform,
			Candidates: candidates,
			FetchedAt:  time.Now().UTC().Format(time.RFC3339),
		}, nil
	}
	if err := validateFilter(found, filter); err != nil {
		return HistoryResult{}, err
	}

	stats, err := c.statistics(ctx, found.Slug, platform)
	if err != nil {
		return HistoryResult{}, err
	}

	keys := candidateVariantKeys(found, filter)
	variants := make([]HistoryVariant, 0, len(keys))
	for _, key := range keys {
		group, ok := stats.byKey[key.String()]
		if !ok {
			continue
		}
		if sumVolume(group.hours48)+sumVolume(group.days90) == 0 {
			continue
		}
		variants = append(variants, historyVariant(group))
		if len(variants) >= maxPriceVariants {
			break
		}
	}

	result := HistoryResult{
		Item:      found.Name,
		Slug:      found.Slug,
		URL:       c.SiteURL + "/items/" + found.Slug,
		Platform:  platform,
		Variants:  variants,
		FetchedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if len(variants) == 0 {
		empty := variantStatistics{key: keys[0]}
		result.Variants = []HistoryVariant{historyVariant(empty)}
		if filter.explicit() {
			result.Note = "No closed trades for this variant in the last 90 days."
		} else {
			result.Note = "No closed trades for the default variants in the last 90 days. Check another rank, subtype, or star count."
		}
	}
	return result, nil
}

func (c *WarframeMarket) volume48h(ctx context.Context, slug, platform string) (int, error) {
	stats, err := c.statistics(ctx, slug, platform)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, group := range stats.variants {
		total += sumVolume(group.hours48)
	}
	return total, nil
}

func (c *WarframeMarket) statistics(ctx context.Context, slug, platform string) (statistics, error) {
	key := platform + ":" + slug
	c.statsMu.Lock()
	cached, ok := c.stats[key]
	c.statsMu.Unlock()
	if ok && time.Since(cached.At) < c.StatsTTL {
		return cached.Stats, nil
	}

	endpoint := "/v1/items/" + url.PathEscape(slug) + "/statistics"
	var response statisticsResponse
	if err := c.getJSON(ctx, endpoint, &response, map[string]string{
		"Platform":  platform,
		"Crossplay": "true",
		"Language":  "en",
	}); err != nil {
		return statistics{}, err
	}
	if len(response.Error) > 0 && string(response.Error) != "null" {
		return statistics{}, fmt.Errorf("warframe.market statistics: %s", truncate(string(response.Error), 200))
	}

	stats := groupStatistics(response.Payload.Closed.Hours48, response.Payload.Closed.Days90)
	c.statsMu.Lock()
	c.stats[key] = cachedStatistics{Stats: stats, At: time.Now()}
	if len(c.stats) > 512 {
		cutoff := time.Now().Add(-time.Hour)
		for cachedKey, cached := range c.stats {
			if cached.At.Before(cutoff) {
				delete(c.stats, cachedKey)
			}
		}
	}
	c.statsMu.Unlock()
	return stats, nil
}

func groupStatistics(hours48, days90 []statisticEntry) statistics {
	byVariant := make(map[string]*variantStatistics)
	order := make([]string, 0, 6)
	add := func(entry statisticEntry) *variantStatistics {
		key := statisticKey(entry)
		id := key.String()
		group, ok := byVariant[id]
		if !ok {
			group = &variantStatistics{key: key}
			byVariant[id] = group
			order = append(order, id)
		}
		return group
	}
	for _, entry := range hours48 {
		group := add(entry)
		group.hours48 = append(group.hours48, entry)
	}
	for _, entry := range days90 {
		group := add(entry)
		group.days90 = append(group.days90, entry)
	}

	variants := make([]variantStatistics, 0, len(byVariant))
	byKey := make(map[string]variantStatistics, len(byVariant))
	for _, id := range order {
		group := byVariant[id]
		sort.SliceStable(group.hours48, func(i, j int) bool { return group.hours48[i].Datetime < group.hours48[j].Datetime })
		sort.SliceStable(group.days90, func(i, j int) bool { return group.days90[i].Datetime < group.days90[j].Datetime })
		variants = append(variants, *group)
		byKey[id] = *group
	}
	return statistics{variants: variants, byKey: byKey}
}

func historyVariant(group variantStatistics) HistoryVariant {
	variant := HistoryVariant{
		Rank:       group.key.rank,
		Subtype:    group.key.subtype,
		AmberStars: group.key.amber,
		CyanStars:  group.key.cyan,
		Charges:    group.key.charges,
		Volume48h:  sumVolume(group.hours48),
		Volume90d:  sumVolume(group.days90),
	}
	variant.Average48h = weightedAverage(group.hours48)
	variant.Change7dPercent = change7d(group.days90)
	if latest, ok := latestTraded(group.hours48); ok {
		median := latest.Median
		variant.LatestMedian = &median
		price := latest.ClosedPrice
		if price <= 0 {
			price = latest.AvgPrice
		}
		if price > 0 {
			variant.LastTrade = &price
		}
		variant.LastTradeAt = latest.Datetime
		if latest.MovingAvg > 0 {
			moving := latest.MovingAvg
			variant.MovingAverage = &moving
		}
	}
	return variant
}

func sumVolume(entries []statisticEntry) int {
	total := 0
	for _, entry := range entries {
		total += entry.Volume
	}
	return total
}

func weightedAverage(entries []statisticEntry) *float64 {
	sum := 0.0
	volume := 0
	for _, entry := range entries {
		if entry.Volume <= 0 {
			continue
		}
		sum += entry.AvgPrice * float64(entry.Volume)
		volume += entry.Volume
	}
	if volume == 0 {
		return nil
	}
	average := round1(sum / float64(volume))
	return &average
}

func latestTraded(entries []statisticEntry) (statisticEntry, bool) {
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Volume > 0 {
			return entries[i], true
		}
	}
	return statisticEntry{}, false
}

func change7d(days []statisticEntry) *float64 {
	traded := make([]statisticEntry, 0, len(days))
	for _, entry := range days {
		if entry.Volume > 0 && entry.Median > 0 {
			traded = append(traded, entry)
		}
	}
	if len(traded) < 2 {
		return nil
	}
	recentCount := min(7, len(traded))
	recent := traded[len(traded)-recentCount:]
	rest := traded[:len(traded)-recentCount]
	if len(rest) == 0 {
		return nil
	}
	prior := rest[len(rest)-min(7, len(rest)):]
	recentAverage := meanMedian(recent)
	priorAverage := meanMedian(prior)
	if priorAverage == 0 {
		return nil
	}
	change := round1((recentAverage - priorAverage) / priorAverage * 100)
	return &change
}

func meanMedian(entries []statisticEntry) float64 {
	if len(entries) == 0 {
		return 0
	}
	sum := 0.0
	for _, entry := range entries {
		sum += entry.Median
	}
	return sum / float64(len(entries))
}
