package price

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"sort"
	"time"
)

// HistoryVariant is closed-trade history at one rank.
type HistoryVariant struct {
	Rank            *int     `json:"rank,omitempty"`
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

type rankStatistics struct {
	rank    *int
	hours48 []statisticEntry
	days90  []statisticEntry
}

type statistics struct {
	ranks []rankStatistics
}

type cachedStatistics struct {
	Stats statistics
	At    time.Time
}

// History returns closed-trade volume and price trend for an item. A ranked
// item with no rank returns rank 0 and max rank.
func (c *WarframeMarket) History(ctx context.Context, itemName, platform string, rank *int) (HistoryResult, error) {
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
	if rank != nil {
		if found.MaxRank == nil {
			rank = nil
		} else if *rank < 0 || *rank > *found.MaxRank {
			return HistoryResult{}, fmt.Errorf("rank %d is out of range for %s", *rank, found.Name)
		}
	}

	stats, err := c.statistics(ctx, found.Slug, platform)
	if err != nil {
		return HistoryResult{}, err
	}

	groups := stats.ranks
	if rank != nil {
		groups = filterRanks(groups, *rank)
		if len(groups) == 0 {
			return HistoryResult{}, fmt.Errorf("no trade history for %s at rank %d", found.Name, *rank)
		}
	} else if found.MaxRank != nil && *found.MaxRank > 0 {
		groups = rankZeroAndMax(groups, *found.MaxRank)
	}

	variants := make([]HistoryVariant, 0, len(groups))
	for _, group := range groups {
		variants = append(variants, historyVariant(group))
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
		result.Note = "No closed trades in the last 90 days."
	}
	return result, nil
}

func (c *WarframeMarket) volume48h(ctx context.Context, slug, platform string) (int, error) {
	stats, err := c.statistics(ctx, slug, platform)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, group := range stats.ranks {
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
	byRank := make(map[string]*rankStatistics)
	order := make([]string, 0, 6)
	add := func(entry statisticEntry) *rankStatistics {
		key := rankKey(entry.ModRank)
		group, ok := byRank[key]
		if !ok {
			group = &rankStatistics{rank: entry.ModRank}
			byRank[key] = group
			order = append(order, key)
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

	ranks := make([]rankStatistics, 0, len(byRank))
	for _, key := range order {
		group := byRank[key]
		sort.SliceStable(group.hours48, func(i, j int) bool { return group.hours48[i].Datetime < group.hours48[j].Datetime })
		sort.SliceStable(group.days90, func(i, j int) bool { return group.days90[i].Datetime < group.days90[j].Datetime })
		ranks = append(ranks, *group)
	}
	sort.SliceStable(ranks, func(i, j int) bool {
		return rankValue(ranks[i].rank) < rankValue(ranks[j].rank)
	})
	return statistics{ranks: ranks}
}

func rankValue(rank *int) int {
	if rank == nil {
		return -1
	}
	return *rank
}

func filterRanks(groups []rankStatistics, rank int) []rankStatistics {
	out := make([]rankStatistics, 0, 1)
	for _, group := range groups {
		if group.rank != nil && *group.rank == rank {
			out = append(out, group)
		}
	}
	return out
}

func rankZeroAndMax(groups []rankStatistics, maxRank int) []rankStatistics {
	selected := make(map[int]rankStatistics)
	for _, group := range groups {
		if group.rank == nil {
			continue
		}
		if *group.rank == 0 || *group.rank == maxRank {
			selected[*group.rank] = group
		}
	}
	if len(selected) == 0 {
		return groups
	}
	out := make([]rankStatistics, 0, len(selected))
	for _, rank := range []int{0, maxRank} {
		if group, ok := selected[rank]; ok {
			out = append(out, group)
		}
	}
	return out
}

func historyVariant(group rankStatistics) HistoryVariant {
	variant := HistoryVariant{
		Rank:      group.rank,
		Volume48h: sumVolume(group.hours48),
		Volume90d: sumVolume(group.days90),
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
	average := math.Round(sum/float64(volume)*10) / 10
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
	change := math.Round((recentAverage-priorAverage)/priorAverage*1000) / 10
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
