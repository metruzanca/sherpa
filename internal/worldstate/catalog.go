package worldstate

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Catalog is the parsed Module:Vendors/data catalog.
type Catalog struct {
	Vendors   map[string]*Vendor
	Revision  string
	FetchedAt time.Time
	order     []string
}

// Vendor is one NPC or store and its catalog of offerings.
type Vendor struct {
	Name         string            `json:"name"`
	Link         string            `json:"link,omitempty"`
	Currency     []string          `json:"currency,omitempty"`
	Ranks        map[string]string `json:"ranks,omitempty"`
	Kind         string            `json:"kind,omitempty"`
	Availability string            `json:"availability,omitempty"`
	Offerings    []Offering        `json:"offerings,omitempty"`
}

// Offering is one item a vendor can sell.
type Offering struct {
	Name           string `json:"name"`
	Type           string `json:"type,omitempty"`
	Cost           []Cost `json:"cost,omitempty"`
	Quantity       int    `json:"quantity,omitempty"`
	Rank           *int   `json:"rank,omitempty"`
	RankName       string `json:"rank_name,omitempty"`
	Prereq         string `json:"prereq,omitempty"`
	RestockSeconds int    `json:"restock_seconds,omitempty"`
	Restock        string `json:"restock,omitempty"`
}

// Cost is one currency amount for an offering.
type Cost struct {
	Currency string `json:"currency"`
	Amount   int    `json:"amount"`
}

// vendorAliases maps common player shorthand to catalog names.
var vendorAliases = map[string]string{
	"baro":            "Baro Ki'Teer",
	"barokiteer":      "Baro Ki'Teer",
	"voidtrader":      "Baro Ki'Teer",
	"simaris":         "Cephalon Simaris",
	"cephalonsimaris": "Cephalon Simaris",
	"varzia":          "Varzia",
	"darvo":           "Darvo",
	"eleanor":         "Eleanor",
	"acrithis":        "Acrithis",
	"ingamemarket":    "In-Game Market",
	"in game market":  "In-Game Market",
	"market":          "In-Game Market",
}

// decodeCatalog turns the parsed Lua value into a catalog.
func decodeCatalog(value any, revision string, fetchedAt time.Time) (*Catalog, error) {
	root, ok := value.(*luaTable)
	if !ok {
		return nil, fmt.Errorf("vendor module is not a table")
	}
	vendorsValue, ok := root.field("Vendors")
	if !ok {
		return nil, fmt.Errorf("vendor module has no Vendors table")
	}
	vendorsTable, ok := vendorsValue.(*luaTable)
	if !ok {
		return nil, fmt.Errorf("vendor module Vendors is not a table")
	}

	catalog := &Catalog{
		Vendors:   make(map[string]*Vendor, len(vendorsTable.fields)),
		Revision:  revision,
		FetchedAt: fetchedAt,
	}
	keys := make([]string, 0, len(vendorsTable.fields))
	for key := range vendorsTable.fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		table, ok := vendorsTable.fields[key].(*luaTable)
		if !ok {
			continue
		}
		vendor, err := decodeVendor(key, table)
		if err != nil {
			return nil, fmt.Errorf("vendor %q: %w", key, err)
		}
		if vendor == nil || len(vendor.Offerings) == 0 {
			continue
		}
		catalog.Vendors[normalizeName(vendor.Name)] = vendor
		catalog.order = append(catalog.order, vendor.Name)
	}
	sort.Strings(catalog.order)
	return catalog, nil
}

func decodeVendor(key string, table *luaTable) (*Vendor, error) {
	name := table.stringField("Name")
	if name == "" {
		name = key
	}
	if strings.TrimSpace(name) == "" {
		return nil, nil
	}
	vendor := &Vendor{
		Name:     name,
		Link:     table.stringField("Link"),
		Kind:     table.stringField("Type"),
		Currency: decodeCurrency(table),
		Ranks:    decodeRanks(table),
	}
	if vendor.Link == "" {
		vendor.Link = name
	}
	if vendor.Kind == "" {
		vendor.Kind = "Store"
	}
	vendor.Availability = "always"
	if strings.EqualFold(vendor.Kind, "Event") {
		vendor.Availability = "event"
	}

	offeringsValue, ok := table.field("Offerings")
	if !ok {
		return vendor, nil
	}
	offeringsTable, ok := offeringsValue.(*luaTable)
	if !ok {
		return nil, fmt.Errorf("Offerings is not a table")
	}
	for _, item := range offeringsTable.items {
		offeringTable, ok := item.(*luaTable)
		if !ok {
			continue
		}
		offering := decodeOffering(offeringTable, vendor)
		if offering.Name == "" {
			continue
		}
		vendor.Offerings = append(vendor.Offerings, offering)
	}
	return vendor, nil
}

func decodeCurrency(vendor *luaTable) []string {
	value, ok := vendor.field("Currency")
	if !ok {
		return nil
	}
	switch currency := value.(type) {
	case string:
		currency = strings.TrimSpace(currency)
		if currency == "" {
			return nil
		}
		return []string{currency}
	case *luaTable:
		out := make([]string, 0, len(currency.items))
		for _, item := range currency.items {
			s, ok := item.(string)
			if !ok || strings.TrimSpace(s) == "" {
				continue
			}
			out = append(out, strings.TrimSpace(s))
		}
		return out
	default:
		return nil
	}
}

func decodeRanks(vendor *luaTable) map[string]string {
	value, ok := vendor.field("Ranks")
	if !ok {
		return nil
	}
	table, ok := value.(*luaTable)
	if !ok {
		return nil
	}
	ranks := make(map[string]string, len(table.fields)+len(table.items))
	for key, value := range table.fields {
		rank, ok := value.(string)
		if !ok {
			continue
		}
		ranks[key] = strings.TrimSpace(rank)
	}
	for index, value := range table.items {
		rank, ok := value.(string)
		if !ok {
			continue
		}
		ranks[strconv.Itoa(index+1)] = strings.TrimSpace(rank)
	}
	if len(ranks) == 0 {
		return nil
	}
	return ranks
}

func decodeOffering(table *luaTable, vendor *Vendor) Offering {
	offering := Offering{Quantity: 1}
	if len(table.items) > 0 {
		if name, ok := table.items[0].(string); ok {
			offering.Name = strings.TrimSpace(name)
		}
	}
	if len(table.items) > 1 {
		if kind, ok := table.items[1].(string); ok {
			offering.Type = strings.TrimSpace(kind)
		}
	}
	if len(table.items) > 2 {
		offering.Cost = decodeCost(table.items[2], vendor.Currency)
	}
	if len(table.items) > 3 {
		if quantity, ok := table.items[3].(float64); ok && quantity > 0 {
			offering.Quantity = int(quantity)
		}
	}

	if prereq, ok := table.field("Prereq"); ok {
		switch value := prereq.(type) {
		case float64:
			rank := int(value)
			offering.Rank = &rank
			offering.RankName = vendor.Ranks[strconv.Itoa(rank)]
		case string:
			offering.Prereq = strings.TrimSpace(value)
		}
	}
	if timer, ok := table.numberField("Timer"); ok && timer > 0 {
		offering.RestockSeconds = int(timer)
		offering.Restock = restockLabel(int(timer))
	}
	return offering
}

func decodeCost(value any, currency []string) []Cost {
	switch cost := value.(type) {
	case float64:
		return []Cost{{Currency: primaryCurrency(currency), Amount: int(cost)}}
	case *luaTable:
		out := make([]Cost, 0, len(cost.fields))
		keys := make([]string, 0, len(cost.fields))
		for key := range cost.fields {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			amount, ok := cost.fields[key].(float64)
			if !ok {
				continue
			}
			out = append(out, Cost{Currency: key, Amount: int(amount)})
		}
		return out
	default:
		return nil
	}
}

func primaryCurrency(currency []string) string {
	if len(currency) == 1 {
		return currency[0]
	}
	if len(currency) > 1 {
		return "mixed"
	}
	return "unknown"
}

func restockLabel(seconds int) string {
	switch {
	case seconds == 86400:
		return "daily"
	case seconds == 604800:
		return "weekly"
	case seconds == 345600:
		return "every 4 days"
	case seconds >= 86400 && seconds%86400 == 0:
		return fmt.Sprintf("every %d days", seconds/86400)
	case seconds >= 3600 && seconds%3600 == 0:
		return fmt.Sprintf("every %d hours", seconds/3600)
	case seconds >= 60 && seconds%60 == 0:
		return fmt.Sprintf("every %d minutes", seconds/60)
	default:
		return fmt.Sprintf("every %d seconds", seconds)
	}
}

// Lookup finds a vendor by name. It returns candidates when the name is
// ambiguous.
func (c *Catalog) Lookup(query string) (*Vendor, []string) {
	if c == nil {
		return nil, nil
	}
	normalized := normalizeName(query)
	if normalized == "" {
		return nil, c.Names()
	}
	if alias, ok := vendorAliases[normalized]; ok {
		normalized = normalizeName(alias)
	}
	if vendor, ok := c.Vendors[normalized]; ok {
		return vendor, nil
	}

	var matches []*Vendor
	for _, vendor := range c.Vendors {
		if strings.Contains(normalizeName(vendor.Name), normalized) {
			matches = append(matches, vendor)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) == 0 {
		return nil, c.Names()
	}
	names := make([]string, 0, len(matches))
	for _, vendor := range matches {
		names = append(names, vendor.Name)
	}
	sort.Strings(names)
	return nil, names
}

// Names returns every vendor name in the catalog.
func (c *Catalog) Names() []string {
	if c == nil {
		return nil
	}
	out := make([]string, len(c.order))
	copy(out, c.order)
	return out
}

// FindOffering returns the offerings whose name matches query.
func (v *Vendor) FindOffering(query string) ([]Offering, []string) {
	query = strings.TrimSpace(query)
	if query == "" {
		return v.Offerings, nil
	}
	normalized := normalizeName(query)
	var matches []Offering
	var names []string
	for _, offering := range v.Offerings {
		if normalizeName(offering.Name) == normalized {
			return []Offering{offering}, nil
		}
		if strings.Contains(normalizeName(offering.Name), normalized) {
			matches = append(matches, offering)
			if len(names) < 10 {
				names = append(names, offering.Name)
			}
		}
	}
	if len(matches) > 0 {
		return matches, nil
	}
	for _, offering := range v.Offerings {
		if len(names) >= 10 {
			break
		}
		names = append(names, offering.Name)
	}
	return nil, names
}

// Rotation describes how a vendor's stock changes. The catalog never reports
// the current selection for a rotating vendor.
type Rotation struct {
	Kind        string `json:"kind,omitempty"`
	DailyReset  string `json:"daily_reset,omitempty"`
	WeeklyReset string `json:"weekly_reset,omitempty"`
	NextChange  string `json:"next_change,omitempty"`
	Note        string `json:"note,omitempty"`
}

func rotationFor(vendor *Vendor, now time.Time) *Rotation {
	var daily, weekly, fourDay bool
	for _, offering := range vendor.Offerings {
		switch offering.RestockSeconds {
		case 86400:
			daily = true
		case 604800:
			weekly = true
		case 345600:
			fourDay = true
		}
	}
	eleanorCoda := vendor.Name == "Eleanor" && hasCodaWeapon(vendor)
	if eleanorCoda {
		fourDay = true
	}
	if !daily && !weekly && !fourDay {
		return nil
	}
	rotation := &Rotation{Kind: "rotating"}
	if daily {
		rotation.Kind = "daily and weekly"
		rotation.DailyReset = formatTime(nextDailyReset(now))
	}
	if weekly {
		rotation.WeeklyReset = formatTime(nextWeeklyReset(now))
	}
	if fourDay {
		rotation.Kind = "batch"
		rotation.NextChange = formatTime(nextBatchChange(now))
		if eleanorCoda {
			rotation.Note = "Coda weapons swap between two batches every 4 days on an 8-day loop. The catalog does not report which batch is active."
		} else {
			rotation.Note = "This vendor's stock changes on a 4-day cycle. The catalog does not report the current selection."
		}
	} else {
		rotation.Note = "The catalog lists the pool and the reset schedule. It does not report the current selection."
	}
	if vendor.Name == "Acrithis" {
		rotation.Note = "Acrithis rotates a subset of her wares daily and a set of five weekly. The catalog lists the pool and the reset times, not the current selection."
	}
	return rotation
}

func hasCodaWeapon(vendor *Vendor) bool {
	for _, offering := range vendor.Offerings {
		name := strings.TrimSpace(offering.Name)
		if strings.HasPrefix(name, "Coda ") || strings.HasPrefix(name, "Dual Coda ") {
			return true
		}
	}
	return false
}

// nextDailyReset returns the next 00:00 UTC.
func nextDailyReset(now time.Time) time.Time {
	now = now.UTC()
	next := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1)
	return next
}

// nextWeeklyReset returns the next Monday 00:00 UTC.
func nextWeeklyReset(now time.Time) time.Time {
	now = now.UTC()
	next := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	for next.Weekday() != time.Monday || !next.After(now) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

// codaEpoch is the start of Eleanor's Coda weapon rotation.
var codaEpoch = time.Date(2025, time.March, 18, 0, 0, 0, 0, time.UTC)

// nextBatchChange returns the next 4-day boundary in the Coda rotation.
func nextBatchChange(now time.Time) time.Time {
	now = now.UTC()
	if now.Before(codaEpoch) {
		return codaEpoch
	}
	period := 4 * 24 * time.Hour
	elapsed := now.Sub(codaEpoch)
	steps := elapsed/period + 1
	return codaEpoch.Add(steps * period)
}
