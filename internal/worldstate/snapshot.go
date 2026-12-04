package worldstate

import "time"

// stateSnapshot is the subset of api.warframestat.us that Sherpa reads.
type stateSnapshot struct {
	Timestamp    string            `json:"timestamp"`
	EarthCycle   stateCycle        `json:"earthCycle"`
	CetusCycle   stateCycle        `json:"cetusCycle"`
	VallisCycle  stateCycle        `json:"vallisCycle"`
	CambionCycle stateCycle        `json:"cambionCycle"`
	ZarimanCycle stateCycle        `json:"zarimanCycle"`
	DuviriCycle  stateDuviriCycle  `json:"duviriCycle"`
	VoidTraders  []stateVoidTrader `json:"voidTraders"`
	VoidTrader   stateVoidTrader   `json:"voidTrader"`
	VaultTrader  stateVoidTrader   `json:"vaultTrader"`
	DailyDeals   []stateDailyDeal  `json:"dailyDeals"`
	SteelPath    stateSteelPath    `json:"steelPath"`
	ArchonHunt   stateArchonHunt   `json:"archonHunt"`
	Sortie       stateSortie       `json:"sortie"`
	Arbitration  stateArbitration  `json:"arbitration"`
	Nightwave    stateNightwave    `json:"nightwave"`
	Fissures     []stateFissure    `json:"fissures"`
	Invasions    []stateInvasion   `json:"invasions"`
	Archimedeas  []stateArchimedea `json:"archimedeas"`
	Simaris      stateSimaris      `json:"simaris"`
	Events       []stateEvent      `json:"events"`
	Calendar     stateCalendar     `json:"calendar"`
}

type stateCycle struct {
	Activation string `json:"activation"`
	Expiry     string `json:"expiry"`
	State      string `json:"state"`
}

type stateDuviriCycle struct {
	Activation string             `json:"activation"`
	Expiry     string             `json:"expiry"`
	State      string             `json:"state"`
	Choices    []stateDuviriGroup `json:"choices"`
}

type stateDuviriGroup struct {
	Category string   `json:"category"`
	Choices  []string `json:"choices"`
}

type stateVoidTrader struct {
	Activation string          `json:"activation"`
	Expiry     string          `json:"expiry"`
	Character  string          `json:"character"`
	Location   string          `json:"location"`
	Inventory  []stateVoidItem `json:"inventory"`
}

type stateVoidItem struct {
	UniqueName string `json:"uniqueName"`
	Item       string `json:"item"`
	Ducats     int    `json:"ducats"`
	Credits    int    `json:"credits"`
}

type stateDailyDeal struct {
	Activation    string `json:"activation"`
	Expiry        string `json:"expiry"`
	Item          string `json:"item"`
	OriginalPrice int    `json:"originalPrice"`
	SalePrice     int    `json:"salePrice"`
	Discount      int    `json:"discount"`
	Total         int    `json:"total"`
	Sold          int    `json:"sold"`
}

type stateSteelPath struct {
	CurrentReward stateSteelReward   `json:"currentReward"`
	Activation    string             `json:"activation"`
	Expiry        string             `json:"expiry"`
	Rotation      []stateSteelReward `json:"rotation"`
}

type stateSteelReward struct {
	Name string `json:"name"`
	Cost int    `json:"cost"`
}

type stateArchonHunt struct {
	Activation string         `json:"activation"`
	Expiry     string         `json:"expiry"`
	Boss       string         `json:"boss"`
	Faction    string         `json:"faction"`
	Missions   []stateMission `json:"missions"`
	Variants   []stateVariant `json:"variants"`
}

type stateSortie struct {
	Activation string         `json:"activation"`
	Expiry     string         `json:"expiry"`
	Boss       string         `json:"boss"`
	Faction    string         `json:"faction"`
	Missions   []stateMission `json:"missions"`
	Variants   []stateVariant `json:"variants"`
}

type stateMission struct {
	Node string `json:"node"`
	Type string `json:"type"`
}

type stateVariant struct {
	Node                string `json:"node"`
	MissionType         string `json:"missionType"`
	Modifier            string `json:"modifier"`
	ModifierDescription string `json:"modifierDescription"`
}

type stateArbitration struct {
	Node       string `json:"node"`
	Type       string `json:"type"`
	Enemy      string `json:"enemy"`
	Activation string `json:"activation"`
	Expiry     string `json:"expiry"`
	Expired    bool   `json:"expired"`
}

type stateNightwave struct {
	Activation       string                `json:"activation"`
	Expiry           string                `json:"expiry"`
	Season           int                   `json:"season"`
	Phase            int                   `json:"phase"`
	ActiveChallenges []stateNightwaveEntry `json:"activeChallenges"`
}

type stateNightwaveEntry struct {
	Title      string `json:"title"`
	Desc       string `json:"desc"`
	Reputation int    `json:"reputation"`
	IsDaily    bool   `json:"isDaily"`
	IsElite    bool   `json:"isElite"`
	Expiry     string `json:"expiry"`
}

type stateFissure struct {
	Node        string `json:"node"`
	MissionType string `json:"missionType"`
	Enemy       string `json:"enemy"`
	Tier        string `json:"tier"`
	TierNum     int    `json:"tierNum"`
	Expiry      string `json:"expiry"`
	IsStorm     bool   `json:"isStorm"`
	IsHard      bool   `json:"isHard"`
}

type stateInvasion struct {
	Node       string       `json:"node"`
	Desc       string       `json:"desc"`
	Attacker   stateFaction `json:"attacker"`
	Defender   stateFaction `json:"defender"`
	Completion float64      `json:"completion"`
	Completed  bool         `json:"completed"`
}

type stateFaction struct {
	Faction string      `json:"faction"`
	Reward  stateReward `json:"reward"`
}

type stateReward struct {
	Items        []string           `json:"items"`
	CountedItems []stateCountedItem `json:"countedItems"`
	Credits      int                `json:"credits"`
}

type stateCountedItem struct {
	Type  string `json:"type"`
	Count int    `json:"count"`
}

type stateArchimedea struct {
	Activation string                   `json:"activation"`
	Expiry     string                   `json:"expiry"`
	Type       string                   `json:"type"`
	Missions   []stateArchimedeaMission `json:"missions"`
}

type stateArchimedeaMission struct {
	Faction     string          `json:"faction"`
	MissionType string          `json:"missionType"`
	Deviation   stateModifier   `json:"deviation"`
	Risks       []stateModifier `json:"risks"`
}

type stateModifier struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	IsHard      bool   `json:"isHard"`
}

type stateSimaris struct {
	Target         string `json:"target"`
	IsTargetActive bool   `json:"isTargetActive"`
}

type stateEvent struct {
	Activation   string             `json:"activation"`
	Expiry       string             `json:"expiry"`
	Description  string             `json:"description"`
	Tooltip      string             `json:"tooltip"`
	Node         string             `json:"node"`
	CurrentScore int                `json:"currentScore"`
	MaximumScore int                `json:"maximumScore"`
	Rewards      []stateEventReward `json:"rewards"`
}

type stateEventReward struct {
	Items        []string           `json:"items"`
	CountedItems []stateCountedItem `json:"countedItems"`
}

type stateCalendar struct {
	Activation    string             `json:"activation"`
	Expiry        string             `json:"expiry"`
	Season        string             `json:"season"`
	YearIteration int                `json:"yearIteration"`
	Days          []stateCalendarDay `json:"days"`
}

type stateCalendarDay struct {
	Date   string               `json:"date"`
	Events []stateCalendarEvent `json:"events"`
}

type stateCalendarEvent struct {
	Type      string                 `json:"type"`
	Challenge stateCalendarChallenge `json:"challenge"`
	Reward    string                 `json:"reward"`
	Upgrade   stateCalendarUpgrade   `json:"upgrade"`
}

type stateCalendarChallenge struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

type stateCalendarUpgrade struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

// currentVoidTrader returns the active trader, else the next scheduled one.
func (s *stateSnapshot) currentVoidTrader(now time.Time) stateVoidTrader {
	var next *stateVoidTrader
	for i := range s.VoidTraders {
		trader := &s.VoidTraders[i]
		if trader.Character == "" {
			continue
		}
		if windowActive(trader.Activation, trader.Expiry, now) {
			return *trader
		}
		start := parseTime(trader.Activation)
		if start.After(now) && (next == nil || start.Before(parseTime(next.Activation))) {
			next = trader
		}
	}
	if next != nil {
		return *next
	}
	return s.VoidTrader
}
