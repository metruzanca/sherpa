package worldstate

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	defaultStateURL = "https://api.warframestat.us"
	defaultUA       = "SherpaBot/0.1 (Discord game guide)"
)

// StateResult is one live world-state answer.
type StateResult struct {
	Topic     string `json:"topic"`
	Platform  string `json:"platform"`
	FetchedAt string `json:"fetched_at,omitempty"`
	Stale     bool   `json:"stale,omitempty"`
	Data      any    `json:"data"`
	Note      string `json:"note,omitempty"`
}

// StateClient fetches and caches the parsed Warframe world state.
type StateClient struct {
	BaseURL   string
	UserAgent string
	HTTP      *http.Client
	CacheTTL  time.Duration
	MaxStale  time.Duration

	mu    sync.Mutex
	cache map[string]cachedSnapshot
}

type cachedSnapshot struct {
	snapshot *stateSnapshot
	at       time.Time
}

// NewStateClient creates a live world-state client.
func NewStateClient(baseURL, userAgent string, cacheTTL time.Duration) *StateClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultStateURL
	}
	if strings.TrimSpace(userAgent) == "" {
		userAgent = defaultUA
	}
	if cacheTTL <= 0 {
		cacheTTL = 60 * time.Second
	}
	return &StateClient{
		BaseURL:   strings.TrimRight(baseURL, "/"),
		UserAgent: userAgent,
		HTTP:      &http.Client{Timeout: 15 * time.Second},
		CacheTTL:  cacheTTL,
		MaxStale:  10 * time.Minute,
		cache:     make(map[string]cachedSnapshot),
	}
}

// WorldState returns one live topic for a platform.
func (c *StateClient) WorldState(ctx context.Context, topic, query, platform string, now time.Time) (StateResult, error) {
	if now.IsZero() {
		now = time.Now()
	}
	topic = normalizeTopic(topic)
	snapshot, stale, fetchedAt, err := c.snapshot(ctx, platform, now)
	if err != nil {
		return StateResult{}, err
	}
	result := StateResult{
		Topic:     topic,
		Platform:  platform,
		FetchedAt: fetchedAt,
		Stale:     stale,
	}
	result.Data, result.Note = stateTopic(snapshot, topic, query, now)
	if result.Data == nil {
		return StateResult{}, fmt.Errorf("unknown world state topic %q", topic)
	}
	return result, nil
}

// LiveVendor returns the live stock or presence for a scheduled vendor.
func (c *StateClient) LiveVendor(ctx context.Context, vendor, platform string, now time.Time) (*LiveVendor, error) {
	if now.IsZero() {
		now = time.Now()
	}
	snapshot, _, _, err := c.snapshot(ctx, platform, now)
	if err != nil {
		return nil, err
	}
	switch normalizeName(vendor) {
	case "baro", "barokiteer", "voidtrader":
		trader := snapshot.currentVoidTrader(now)
		return liveVoidTrader(trader, now), nil
	case "varzia":
		trader := snapshot.VaultTrader
		live := liveVoidTrader(trader, now)
		live.Note = "Varzia's catalog lists her possible offerings. Her live stock is not reported here."
		live.Inventory = nil
		live.InventoryTotal = 0
		return live, nil
	case "darvo":
		return liveDarvo(snapshot.DailyDeals, now), nil
	default:
		return nil, nil
	}
}

func (c *StateClient) snapshot(ctx context.Context, platform string, now time.Time) (*stateSnapshot, bool, string, error) {
	path, err := platformPath(platform)
	if err != nil {
		return nil, false, "", err
	}
	platform = path

	c.mu.Lock()
	defer c.mu.Unlock()
	if cached, ok := c.cache[platform]; ok {
		age := now.Sub(cached.at)
		if age < c.CacheTTL {
			return cached.snapshot, false, fetchedAt(cached.snapshot, cached.at), nil
		}
	}

	snapshot, err := c.fetch(ctx, platform)
	if err != nil {
		if cached, ok := c.cache[platform]; ok && now.Sub(cached.at) < c.MaxStale {
			return cached.snapshot, true, fetchedAt(cached.snapshot, cached.at), nil
		}
		return nil, false, "", err
	}
	c.cache[platform] = cachedSnapshot{snapshot: snapshot, at: now}
	return snapshot, false, fetchedAt(snapshot, now), nil
}

func (c *StateClient) fetch(ctx context.Context, platform string) (*stateSnapshot, error) {
	endpoint := c.BaseURL + "/" + platform
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("cannot create world state request: %w", err)
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("world state request failed: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("cannot read world state response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("world state returned status %d", resp.StatusCode)
	}
	var snapshot stateSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return nil, fmt.Errorf("cannot decode world state response: %w", err)
	}
	if strings.TrimSpace(snapshot.Timestamp) == "" {
		return nil, fmt.Errorf("world state response has no timestamp")
	}
	return &snapshot, nil
}

func (c *StateClient) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func platformPath(platform string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "", "pc":
		return "pc", nil
	case "ps4", "playstation":
		return "ps4", nil
	case "xbox", "xb1":
		return "xb1", nil
	case "switch", "swi":
		return "swi", nil
	default:
		return "", fmt.Errorf("world state is not available for platform %q", platform)
	}
}

func fetchedAt(snapshot *stateSnapshot, fallback time.Time) string {
	if snapshot != nil {
		if parsed := parseTime(snapshot.Timestamp); !parsed.IsZero() {
			return formatTime(parsed)
		}
	}
	return formatTime(fallback)
}

var stateTopics = []string{
	"overview", "reset", "earth", "cetus", "vallis", "cambion", "zariman", "duviri",
	"void_trader", "varzia", "darvo", "steel_path", "archon_hunt", "nightwave",
	"calendar", "fissures", "sortie", "arbitration", "invasions", "archimedea",
	"simaris", "events",
}

var topicAliases = map[string]string{
	"baro":        "void_trader",
	"voidtrader":  "void_trader",
	"trader":      "void_trader",
	"circuit":     "duviri",
	"steelpath":   "steel_path",
	"archon":      "archon_hunt",
	"archonhunt":  "archon_hunt",
	"archimedeas": "archimedea",
	"1999":        "calendar",
}

func normalizeTopic(topic string) string {
	topic = strings.ToLower(strings.TrimSpace(topic))
	topic = strings.ReplaceAll(topic, "-", "_")
	if alias, ok := topicAliases[topic]; ok {
		return alias
	}
	return topic
}

func stateTopic(snapshot *stateSnapshot, topic, query string, now time.Time) (any, string) {
	query = strings.TrimSpace(query)
	switch topic {
	case "overview":
		return stateOverview(snapshot, now), ""
	case "reset":
		return stateReset(snapshot, now), ""
	case "earth":
		return cycleData("earth", snapshot.EarthCycle, now), ""
	case "cetus":
		return cycleData("cetus", snapshot.CetusCycle, now), ""
	case "vallis":
		return cycleData("vallis", snapshot.VallisCycle, now), ""
	case "cambion":
		return cycleData("cambion", snapshot.CambionCycle, now), ""
	case "zariman":
		return cycleData("zariman", snapshot.ZarimanCycle, now), ""
	case "duviri":
		return duviriData(snapshot.DuviriCycle, now), ""
	case "void_trader":
		return traderData(snapshot.currentVoidTrader(now), now), ""
	case "varzia":
		return traderData(snapshot.VaultTrader, now), ""
	case "darvo":
		return darvoData(snapshot.DailyDeals, now), ""
	case "steel_path":
		return steelPathData(snapshot.SteelPath, now), ""
	case "archon_hunt":
		return archonData(snapshot.ArchonHunt, now), ""
	case "nightwave":
		return nightwaveData(snapshot.Nightwave, query, now), ""
	case "calendar":
		return calendarData(snapshot.Calendar, query, now), ""
	case "fissures":
		return fissureData(snapshot.Fissures, query, now), ""
	case "sortie":
		return sortieData(snapshot.Sortie, now), ""
	case "arbitration":
		return arbitrationData(snapshot.Arbitration, now), ""
	case "invasions":
		return invasionData(snapshot.Invasions, query, now), ""
	case "archimedea":
		return archimedeaData(snapshot.Archimedeas, query, now), ""
	case "simaris":
		return map[string]any{"target": snapshot.Simaris.Target, "target_active": snapshot.Simaris.IsTargetActive}, ""
	case "events":
		return eventData(snapshot.Events, query, now), ""
	default:
		return nil, ""
	}
}

func stateOverview(snapshot *stateSnapshot, now time.Time) map[string]any {
	daily := nextDailyReset(now)
	weekly := nextWeeklyReset(now)
	trader := snapshot.currentVoidTrader(now)
	overview := map[string]any{
		"daily_reset":  formatTime(daily),
		"daily_left":   timeLeft(now, daily),
		"weekly_reset": formatTime(weekly),
		"weekly_left":  timeLeft(now, weekly),
		"earth":        snapshot.EarthCycle.State,
		"cetus":        snapshot.CetusCycle.State,
		"vallis":       snapshot.VallisCycle.State,
		"cambion":      snapshot.CambionCycle.State,
		"zariman":      snapshot.ZarimanCycle.State,
		"duviri":       snapshot.DuviriCycle.State,
		"archon":       snapshot.ArchonHunt.Boss,
		"sortie":       snapshot.Sortie.Boss,
		"nightwave":    snapshot.Nightwave.Season,
		"simaris":      snapshot.Simaris.Target,
	}
	if arbitrationActive(snapshot.Arbitration, now) {
		overview["arbitration"] = snapshot.Arbitration.Node
	}
	if snapshot.SteelPath.CurrentReward.Name != "" {
		overview["steel_path"] = snapshot.SteelPath.CurrentReward.Name
	}
	if trader.Character != "" {
		overview["void_trader"] = map[string]any{
			"active":    windowActive(trader.Activation, trader.Expiry, now),
			"location":  trader.Location,
			"time_left": traderTimeLeft(trader, now),
		}
	}
	if snapshot.VaultTrader.Character != "" {
		overview["varzia"] = map[string]any{
			"active":    windowActive(snapshot.VaultTrader.Activation, snapshot.VaultTrader.Expiry, now),
			"time_left": traderTimeLeft(snapshot.VaultTrader, now),
		}
	}
	if deal := firstActiveDeal(snapshot.DailyDeals, now); deal != nil {
		overview["darvo"] = map[string]any{
			"item":       deal.Item,
			"sale_price": deal.SalePrice,
			"discount":   deal.Discount,
			"time_left":  timeLeft(now, parseTime(deal.Expiry)),
		}
	}
	if len(snapshot.Events) > 0 {
		overview["events"] = len(snapshot.Events)
	}
	return overview
}

func stateReset(snapshot *stateSnapshot, now time.Time) map[string]any {
	daily := nextDailyReset(now)
	weekly := nextWeeklyReset(now)
	trader := snapshot.currentVoidTrader(now)
	data := map[string]any{
		"daily_reset":       formatTime(daily),
		"daily_left":        timeLeft(now, daily),
		"weekly_reset":      formatTime(weekly),
		"weekly_left":       timeLeft(now, weekly),
		"nightwave_expiry":  formatTime(parseTime(snapshot.Nightwave.Expiry)),
		"nightwave_left":    timeLeft(now, parseTime(snapshot.Nightwave.Expiry)),
		"archon_expiry":     formatTime(parseTime(snapshot.ArchonHunt.Expiry)),
		"archon_left":       timeLeft(now, parseTime(snapshot.ArchonHunt.Expiry)),
		"steel_path_expiry": formatTime(parseTime(snapshot.SteelPath.Expiry)),
		"steel_path_left":   timeLeft(now, parseTime(snapshot.SteelPath.Expiry)),
		"duviri_expiry":     formatTime(parseTime(snapshot.DuviriCycle.Expiry)),
		"duviri_left":       timeLeft(now, parseTime(snapshot.DuviriCycle.Expiry)),
	}
	if trader.Character != "" {
		data["void_trader"] = traderData(trader, now)
	}
	if snapshot.VaultTrader.Character != "" {
		data["varzia"] = traderData(snapshot.VaultTrader, now)
	}
	if deal := firstActiveDeal(snapshot.DailyDeals, now); deal != nil {
		data["darvo_expiry"] = formatTime(parseTime(deal.Expiry))
		data["darvo_left"] = timeLeft(now, parseTime(deal.Expiry))
	}
	return data
}

func cycleData(name string, cycle stateCycle, now time.Time) map[string]any {
	expiry := parseTime(cycle.Expiry)
	return map[string]any{
		"cycle":      name,
		"state":      cycle.State,
		"expires_at": formatTime(expiry),
		"time_left":  timeLeft(now, expiry),
	}
}

func duviriData(cycle stateDuviriCycle, now time.Time) map[string]any {
	expiry := parseTime(cycle.Expiry)
	choices := make(map[string][]string, len(cycle.Choices))
	for _, group := range cycle.Choices {
		if strings.TrimSpace(group.Category) == "" {
			continue
		}
		choices[group.Category] = group.Choices
	}
	return map[string]any{
		"state":      cycle.State,
		"expires_at": formatTime(expiry),
		"time_left":  timeLeft(now, expiry),
		"choices":    choices,
	}
}

func traderData(trader stateVoidTrader, now time.Time) map[string]any {
	activation := parseTime(trader.Activation)
	expiry := parseTime(trader.Expiry)
	active := windowActive(trader.Activation, trader.Expiry, now)
	data := map[string]any{
		"character":       trader.Character,
		"location":        trader.Location,
		"active":          active,
		"starts_at":       formatTime(activation),
		"ends_at":         formatTime(expiry),
		"inventory_total": len(trader.Inventory),
		"time_left":       traderTimeLeft(trader, now),
	}
	if !active {
		data["note"] = "Not here yet."
	}
	return data
}

func traderTimeLeft(trader stateVoidTrader, now time.Time) string {
	if windowActive(trader.Activation, trader.Expiry, now) {
		return timeLeft(now, parseTime(trader.Expiry))
	}
	return timeLeft(now, parseTime(trader.Activation))
}

func windowActive(activation, expiry string, now time.Time) bool {
	start := parseTime(activation)
	end := parseTime(expiry)
	return !start.IsZero() && !end.IsZero() && now.After(start) && now.Before(end)
}

func darvoData(deals []stateDailyDeal, now time.Time) map[string]any {
	items := make([]map[string]any, 0, len(deals))
	for _, deal := range deals {
		expiry := parseTime(deal.Expiry)
		if !expiry.IsZero() && !expiry.After(now) {
			continue
		}
		remaining := deal.Total - deal.Sold
		if remaining < 0 {
			remaining = 0
		}
		items = append(items, map[string]any{
			"item":           deal.Item,
			"original_price": deal.OriginalPrice,
			"sale_price":     deal.SalePrice,
			"discount":       deal.Discount,
			"remaining":      remaining,
			"expires_at":     formatTime(expiry),
			"time_left":      timeLeft(now, expiry),
		})
	}
	if len(items) == 0 {
		return map[string]any{"active": false}
	}
	return map[string]any{"active": true, "items": items}
}

func firstActiveDeal(deals []stateDailyDeal, now time.Time) *stateDailyDeal {
	for i := range deals {
		expiry := parseTime(deals[i].Expiry)
		if expiry.IsZero() || expiry.After(now) {
			return &deals[i]
		}
	}
	return nil
}

func steelPathData(steel stateSteelPath, now time.Time) map[string]any {
	expiry := parseTime(steel.Expiry)
	rotation := make([]map[string]any, 0, len(steel.Rotation))
	for _, reward := range steel.Rotation {
		rotation = append(rotation, map[string]any{"name": reward.Name, "cost": reward.Cost})
	}
	return map[string]any{
		"current_reward": map[string]any{"name": steel.CurrentReward.Name, "cost": steel.CurrentReward.Cost},
		"expires_at":     formatTime(expiry),
		"time_left":      timeLeft(now, expiry),
		"rotation":       rotation,
	}
}

func archonData(archon stateArchonHunt, now time.Time) map[string]any {
	expiry := parseTime(archon.Expiry)
	return map[string]any{
		"boss":       archon.Boss,
		"faction":    archon.Faction,
		"missions":   missionData(archon.Missions, archon.Variants),
		"expires_at": formatTime(expiry),
		"time_left":  timeLeft(now, expiry),
	}
}

func sortieData(sortie stateSortie, now time.Time) map[string]any {
	expiry := parseTime(sortie.Expiry)
	return map[string]any{
		"boss":       sortie.Boss,
		"faction":    sortie.Faction,
		"missions":   missionData(sortie.Missions, sortie.Variants),
		"expires_at": formatTime(expiry),
		"time_left":  timeLeft(now, expiry),
	}
}

func missionData(missions []stateMission, variants []stateVariant) []map[string]any {
	out := make([]map[string]any, 0, len(missions)+len(variants))
	for _, mission := range missions {
		out = append(out, map[string]any{
			"node":    mission.Node,
			"mission": mission.Type,
		})
	}
	for _, variant := range variants {
		entry := map[string]any{
			"node":    variant.Node,
			"mission": variant.MissionType,
		}
		if variant.Modifier != "" {
			entry["modifier"] = variant.Modifier
		}
		if variant.ModifierDescription != "" {
			entry["modifier_description"] = truncateText(variant.ModifierDescription, 200)
		}
		out = append(out, entry)
	}
	return out
}

func arbitrationData(arbitration stateArbitration, now time.Time) map[string]any {
	expiry := parseTime(arbitration.Expiry)
	if !arbitrationActive(arbitration, now) {
		return map[string]any{"active": false}
	}
	return map[string]any{
		"active":     true,
		"node":       arbitration.Node,
		"mission":    arbitration.Type,
		"enemy":      arbitration.Enemy,
		"expires_at": formatTime(expiry),
		"time_left":  timeLeft(now, expiry),
	}
}

func arbitrationActive(arbitration stateArbitration, now time.Time) bool {
	expiry := parseTime(arbitration.Expiry)
	return !arbitration.Expired && !expiry.IsZero() && expiry.After(now)
}

func nightwaveData(nightwave stateNightwave, query string, now time.Time) map[string]any {
	expiry := parseTime(nightwave.Expiry)
	challenges := make([]map[string]any, 0, len(nightwave.ActiveChallenges))
	for _, challenge := range nightwave.ActiveChallenges {
		if !matchesQuery(query, challenge.Title, challenge.Desc) {
			continue
		}
		challengeExpiry := parseTime(challenge.Expiry)
		challenges = append(challenges, map[string]any{
			"title":      challenge.Title,
			"desc":       truncateText(challenge.Desc, 240),
			"reputation": challenge.Reputation,
			"daily":      challenge.IsDaily,
			"elite":      challenge.IsElite,
			"expires_at": formatTime(challengeExpiry),
			"time_left":  timeLeft(now, challengeExpiry),
		})
		if len(challenges) >= 12 {
			break
		}
	}
	return map[string]any{
		"season":     nightwave.Season,
		"phase":      nightwave.Phase,
		"expires_at": formatTime(expiry),
		"time_left":  timeLeft(now, expiry),
		"challenges": challenges,
		"total":      len(nightwave.ActiveChallenges),
	}
}

func calendarData(calendar stateCalendar, query string, now time.Time) map[string]any {
	expiry := parseTime(calendar.Expiry)
	days := make([]map[string]any, 0, len(calendar.Days))
	for _, day := range calendar.Days {
		events := make([]map[string]any, 0, len(day.Events))
		for _, event := range day.Events {
			title := event.Challenge.Title
			if title == "" {
				title = event.Upgrade.Title
			}
			description := event.Challenge.Description
			if description == "" {
				description = event.Upgrade.Description
			}
			if !matchesQuery(query, event.Type, title, event.Reward, description) {
				continue
			}
			entry := map[string]any{"type": event.Type}
			if title != "" {
				entry["title"] = title
			}
			if description != "" {
				entry["description"] = truncateText(description, 200)
			}
			if event.Reward != "" {
				entry["reward"] = event.Reward
			}
			events = append(events, entry)
			if len(events) >= 4 {
				break
			}
		}
		if len(events) > 0 {
			days = append(days, map[string]any{"date": day.Date, "events": events})
		}
		if len(days) >= 8 {
			break
		}
	}
	return map[string]any{
		"season":         calendar.Season,
		"year_iteration": calendar.YearIteration,
		"expires_at":     formatTime(expiry),
		"time_left":      timeLeft(now, expiry),
		"days":           days,
		"total_days":     len(calendar.Days),
	}
}

func fissureData(fissures []stateFissure, query string, now time.Time) map[string]any {
	ordered := append([]stateFissure(nil), fissures...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].TierNum != ordered[j].TierNum {
			return ordered[i].TierNum < ordered[j].TierNum
		}
		return parseTime(ordered[i].Expiry).Before(parseTime(ordered[j].Expiry))
	})
	items := make([]map[string]any, 0, len(ordered))
	for _, fissure := range ordered {
		if !matchesQuery(query, fissure.Tier, fissure.MissionType, fissure.Node, fissure.Enemy) {
			continue
		}
		expiry := parseTime(fissure.Expiry)
		if !expiry.IsZero() && !expiry.After(now) {
			continue
		}
		entry := map[string]any{
			"tier":       fissure.Tier,
			"mission":    fissure.MissionType,
			"node":       fissure.Node,
			"enemy":      fissure.Enemy,
			"expires_at": formatTime(expiry),
			"time_left":  timeLeft(now, expiry),
		}
		if fissure.IsStorm {
			entry["storm"] = true
		}
		if fissure.IsHard {
			entry["steel_path"] = true
		}
		items = append(items, entry)
		if len(items) >= 15 {
			break
		}
	}
	return map[string]any{"items": items, "total": len(fissures)}
}

func invasionData(invasions []stateInvasion, query string, now time.Time) map[string]any {
	items := make([]map[string]any, 0, len(invasions))
	for _, invasion := range invasions {
		if invasion.Completed || invasion.Completion >= 100 {
			continue
		}
		attackerReward := rewardList(invasion.Attacker.Reward)
		defenderReward := rewardList(invasion.Defender.Reward)
		if !matchesQuery(query, invasion.Node, invasion.Desc, invasion.Attacker.Faction, invasion.Defender.Faction, strings.Join(attackerReward, " "), strings.Join(defenderReward, " ")) {
			continue
		}
		items = append(items, map[string]any{
			"node":            invasion.Node,
			"desc":            invasion.Desc,
			"attacker":        invasion.Attacker.Faction,
			"defender":        invasion.Defender.Faction,
			"completion":      roundPercent(invasion.Completion),
			"attacker_reward": attackerReward,
			"defender_reward": defenderReward,
		})
		if len(items) >= 10 {
			break
		}
	}
	return map[string]any{"items": items, "total": len(invasions)}
}

func archimedeaData(runs []stateArchimedea, query string, now time.Time) map[string]any {
	items := make([]map[string]any, 0, len(runs))
	for _, run := range runs {
		expiry := parseTime(run.Expiry)
		missions := make([]map[string]any, 0, len(run.Missions))
		for _, mission := range run.Missions {
			if !matchesQuery(query, run.Type, mission.Faction, mission.MissionType, mission.Deviation.Name, strings.Join(riskNames(mission.Risks), " ")) {
				continue
			}
			entry := map[string]any{
				"faction":    mission.Faction,
				"mission":    mission.MissionType,
				"deviation":  mission.Deviation.Name,
				"risks":      riskNames(mission.Risks),
				"hard_risks": hardRiskNames(mission.Risks),
			}
			if mission.Deviation.Description != "" {
				entry["deviation_description"] = truncateText(mission.Deviation.Description, 200)
			}
			missions = append(missions, entry)
			if len(missions) >= 3 {
				break
			}
		}
		if len(missions) == 0 && strings.TrimSpace(query) != "" {
			continue
		}
		items = append(items, map[string]any{
			"type":       run.Type,
			"missions":   missions,
			"expires_at": formatTime(expiry),
			"time_left":  timeLeft(now, expiry),
		})
	}
	return map[string]any{"items": items, "total": len(runs)}
}

func eventData(events []stateEvent, query string, now time.Time) map[string]any {
	items := make([]map[string]any, 0, len(events))
	for _, event := range events {
		expiry := parseTime(event.Expiry)
		if !expiry.IsZero() && !expiry.After(now) {
			continue
		}
		rewards := eventRewards(event.Rewards)
		if !matchesQuery(query, event.Description, event.Tooltip, event.Node, strings.Join(rewards, " ")) {
			continue
		}
		items = append(items, map[string]any{
			"description": event.Description,
			"tooltip":     truncateText(event.Tooltip, 200),
			"node":        event.Node,
			"score":       fmt.Sprintf("%d/%d", event.CurrentScore, event.MaximumScore),
			"rewards":     rewards,
			"expires_at":  formatTime(expiry),
			"time_left":   timeLeft(now, expiry),
		})
		if len(items) >= 8 {
			break
		}
	}
	return map[string]any{"items": items, "total": len(events)}
}

func riskNames(risks []stateModifier) []string {
	out := make([]string, 0, len(risks))
	for _, risk := range risks {
		if risk.Name != "" {
			out = append(out, risk.Name)
		}
	}
	return out
}

func hardRiskNames(risks []stateModifier) []string {
	out := make([]string, 0, len(risks))
	for _, risk := range risks {
		if risk.IsHard && risk.Name != "" {
			out = append(out, risk.Name)
		}
	}
	return out
}

func rewardList(reward stateReward) []string {
	out := make([]string, 0, len(reward.Items)+len(reward.CountedItems)+1)
	seen := make(map[string]bool, cap(out))
	add := func(value string) {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			return
		}
		seen[value] = true
		out = append(out, value)
	}
	for _, item := range reward.Items {
		add(item)
	}
	for _, item := range reward.CountedItems {
		if strings.TrimSpace(item.Type) == "" {
			continue
		}
		if item.Count > 1 {
			add(fmt.Sprintf("%s x%d", item.Type, item.Count))
		} else {
			add(item.Type)
		}
	}
	if reward.Credits > 0 {
		add(fmt.Sprintf("%d credits", reward.Credits))
	}
	return out
}

func eventRewards(rewards []stateEventReward) []string {
	var out []string
	for _, reward := range rewards {
		out = append(out, rewardList(stateReward{Items: reward.Items, CountedItems: reward.CountedItems})...)
		if len(out) >= 8 {
			return out[:8]
		}
	}
	return out
}

func matchesQuery(query string, values ...string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return true
	}
	for _, value := range values {
		if strings.Contains(strings.ToLower(value), query) {
			return true
		}
	}
	return false
}

func truncateText(text string, max int) string {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\n", " "))
	if max <= 0 || len([]rune(text)) <= max {
		return text
	}
	runes := []rune(text)
	return string(runes[:max]) + "..."
}

func roundPercent(value float64) float64 {
	if value < 0 {
		return 0
	}
	if value > 100 {
		return 100
	}
	return float64(int(value*10+0.5)) / 10
}
