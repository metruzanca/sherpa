package worldstate

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const stateFixture = `{
	"timestamp": "2026-12-04T22:00:00.000Z",
	"earthCycle": {"state": "night", "expiry": "2026-12-05T00:00:00.000Z"},
	"cetusCycle": {"state": "day", "expiry": "2026-12-04T23:14:00.000Z"},
	"vallisCycle": {"state": "cold", "expiry": "2026-12-04T23:26:48.000Z"},
	"cambionCycle": {"state": "fass", "expiry": "2026-12-04T23:14:00.000Z"},
	"zarimanCycle": {"state": "corpus", "expiry": "2026-12-05T00:04:00.000Z"},
	"duviriCycle": {
		"state": "anger",
		"expiry": "2026-12-05T00:00:00.000Z",
		"choices": [
			{"category": "normal", "choices": ["Excalibur", "Trinity"]},
			{"category": "hard", "choices": ["Torid", "Miter"]}
		]
	},
	"voidTraders": [{
		"activation": "2026-12-11T14:00:00.000Z",
		"expiry": "2026-12-13T14:00:00.000Z",
		"character": "Baro Ki'Teer",
		"location": "Larunda Relay (Mercury)",
		"inventory": []
	}],
	"vaultTrader": {
		"activation": "2026-11-26T19:00:00.000Z",
		"expiry": "2027-01-07T19:20:00.000Z",
		"character": "Varzia",
		"location": "Maroo's Bazaar (Mars)",
		"inventory": [{"item": "Sevagoth Prime", "ducats": 3}]
	},
	"dailyDeals": [{
		"activation": "2026-12-04T15:00:00.000Z",
		"expiry": "2026-12-05T17:00:00.000Z",
		"item": "Ankyros",
		"originalPrice": 125,
		"salePrice": 75,
		"discount": 40,
		"total": 150,
		"sold": 6
	}],
	"steelPath": {
		"currentReward": {"name": "3x Forma", "cost": 75},
		"expiry": "2026-12-06T23:59:59.000Z",
		"rotation": [{"name": "Umbra Forma Blueprint", "cost": 150}]
	},
	"archonHunt": {
		"expiry": "2026-12-07T00:00:00.000Z",
		"boss": "Archon Amar",
		"faction": "Narmer",
		"missions": [{"node": "Ara (Mars)", "type": "Extermination"}]
	},
	"sortie": {
		"expiry": "2026-12-05T17:00:00.000Z",
		"boss": "Hyena Pack",
		"faction": "Corpus",
		"variants": [{
			"node": "Sao (Neptune)",
			"missionType": "Mobile Defense",
			"modifier": "Energy Reduction",
			"modifierDescription": "Maximum Warframe Energy capacity is quartered."
		}]
	},
	"arbitration": {
		"node": "SolNode000",
		"type": "Unknown",
		"enemy": "Tenno",
		"expiry": "+275760-09-13T00:00:00.000Z",
		"expired": true
	},
	"nightwave": {
		"expiry": "2027-03-08T00:00:00.000Z",
		"season": 18,
		"phase": 0,
		"activeChallenges": [
			{"title": "Mow Them Down", "desc": "Kill 150 Enemies with a Primary Weapon", "reputation": 1000, "isDaily": true, "expiry": "2026-12-05T00:00:00.000Z"},
			{"title": "Graffiti", "desc": "Deploy a Glyph while in a mission", "reputation": 1000, "isDaily": true, "expiry": "2026-12-06T00:00:00.000Z"}
		]
	},
	"fissures": [
		{"node": "Koro (Kuva Fortress)", "missionType": "Assault", "enemy": "Grineer", "tier": "Requiem", "tierNum": 5, "expiry": "2026-12-05T00:00:00.000Z"},
		{"node": "Persto (Deimos)", "missionType": "Survival", "enemy": "The Murmur", "tier": "Omnia", "tierNum": 6, "expiry": "2026-12-05T01:00:00.000Z"}
	],
	"invasions": [{
		"node": "Adaro (Sedna)",
		"desc": "Corpus Siege",
		"attacker": {"faction": "Corpus", "reward": {"countedItems": [{"type": "Fieldron", "count": 3}]}},
		"defender": {"faction": "Grineer", "reward": {"countedItems": [{"type": "Detonite Injector", "count": 3}]}},
		"completion": 79.9,
		"completed": false
	}],
	"archimedeas": [{
		"expiry": "2026-12-07T00:00:00.000Z",
		"type": "C T_ H E X",
		"missions": [{
			"faction": "Techrot",
			"missionType": "Survival",
			"deviation": {"name": "Sporogenesis", "description": "Techrot Tumors appear."},
			"risks": [{"name": "It's Alive"}, {"name": "Dense Fog", "isHard": true}]
		}]
	}],
	"simaris": {"target": "Guardsman", "isTargetActive": false},
	"events": [{
		"expiry": "2026-12-18T17:00:00.000Z",
		"description": "Thermia Fractures",
		"tooltip": "Seal fractures across the Orb Vallis",
		"node": "Orb Vallis (Venus)",
		"currentScore": 1,
		"maximumScore": 100,
		"rewards": [{"items": ["Opticor Vandal"]}]
	}],
	"calendar": {
		"expiry": "2026-12-07T00:00:00.000Z",
		"season": "Summer",
		"yearIteration": 25,
		"days": [{"date": "1999-07-04T00:00:00.000Z", "events": [{"type": "To Do", "challenge": {"title": "Null and Void", "description": "Kill 100 Techrot with Abilities"}}]}]
	}
}`

const baroActiveFixture = `{
	"timestamp": "2026-12-04T22:00:00.000Z",
	"voidTraders": [{
		"activation": "2026-12-04T14:00:00.000Z",
		"expiry": "2026-12-06T14:00:00.000Z",
		"character": "Baro Ki'Teer",
		"location": "Larunda Relay (Mercury)",
		"inventory": [
			{"item": "Primed Continuity", "ducats": 300, "credits": 0},
			{"item": "Primed Flow", "ducats": 250, "credits": 0}
		]
	}],
	"vaultTrader": {
		"activation": "2026-11-26T19:00:00.000Z",
		"expiry": "2027-01-07T19:20:00.000Z",
		"character": "Varzia",
		"location": "Maroo's Bazaar (Mars)",
		"inventory": [{"item": "Sevagoth Prime", "ducats": 3}]
	},
	"dailyDeals": [{
		"activation": "2026-12-04T15:00:00.000Z",
		"expiry": "2026-12-05T17:00:00.000Z",
		"item": "Ankyros",
		"originalPrice": 125,
		"salePrice": 75,
		"discount": 40,
		"total": 150,
		"sold": 6
	}]
}`

func testStateServer(t *testing.T, fixture string) (*httptest.Server, *int32) {
	t.Helper()
	var requests int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requests, 1)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, fixture)
	}))
	t.Cleanup(server.Close)
	return server, &requests
}

func decodeData(t *testing.T, value any) map[string]any {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestWorldStateTopics(t *testing.T) {
	server, _ := testStateServer(t, stateFixture)
	client := NewStateClient(server.URL, "test", time.Minute)
	client.HTTP = server.Client()
	now := time.Date(2026, 12, 4, 22, 30, 0, 0, time.UTC)

	cetus, err := client.WorldState(context.Background(), "cetus", "", "pc", now)
	if err != nil {
		t.Fatal(err)
	}
	if data := decodeData(t, cetus.Data); data["state"] != "day" || data["time_left"] != "44m" {
		t.Fatalf("unexpected cetus %#v", data)
	}

	overview, err := client.WorldState(context.Background(), "overview", "", "pc", now)
	if err != nil {
		t.Fatal(err)
	}
	overviewData := decodeData(t, overview.Data)
	if overviewData["cetus"] != "day" || overviewData["duviri"] != "anger" {
		t.Fatalf("unexpected overview %#v", overviewData)
	}
	if _, ok := overviewData["arbitration"]; ok {
		t.Fatalf("expired arbitration should be omitted: %#v", overviewData)
	}

	voidTrader, err := client.WorldState(context.Background(), "baro", "", "pc", now)
	if err != nil {
		t.Fatal(err)
	}
	traderData := decodeData(t, voidTrader.Data)
	if traderData["active"] != false || traderData["location"] != "Larunda Relay (Mercury)" {
		t.Fatalf("unexpected void trader %#v", traderData)
	}

	darvo, err := client.WorldState(context.Background(), "darvo", "", "pc", now)
	if err != nil {
		t.Fatal(err)
	}
	darvoData := decodeData(t, darvo.Data)
	items, _ := darvoData["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["item"] != "Ankyros" {
		t.Fatalf("unexpected darvo %#v", darvoData)
	}

	fissures, err := client.WorldState(context.Background(), "fissures", "Requiem", "pc", now)
	if err != nil {
		t.Fatal(err)
	}
	fissureData := decodeData(t, fissures.Data)
	fissureItems, _ := fissureData["items"].([]any)
	if len(fissureItems) != 1 || fissureItems[0].(map[string]any)["tier"] != "Requiem" {
		t.Fatalf("unexpected fissures %#v", fissureData)
	}

	nightwave, err := client.WorldState(context.Background(), "nightwave", "Glyph", "pc", now)
	if err != nil {
		t.Fatal(err)
	}
	nightwaveData := decodeData(t, nightwave.Data)
	challenges, _ := nightwaveData["challenges"].([]any)
	if len(challenges) != 1 || challenges[0].(map[string]any)["title"] != "Graffiti" {
		t.Fatalf("unexpected nightwave %#v", nightwaveData)
	}

	simaris, err := client.WorldState(context.Background(), "simaris", "", "pc", now)
	if err != nil {
		t.Fatal(err)
	}
	if data := decodeData(t, simaris.Data); data["target"] != "Guardsman" {
		t.Fatalf("unexpected simaris %#v", data)
	}

	arbitration, err := client.WorldState(context.Background(), "arbitration", "", "pc", now)
	if err != nil {
		t.Fatal(err)
	}
	if data := decodeData(t, arbitration.Data); data["active"] != false {
		t.Fatalf("unexpected arbitration %#v", data)
	}

	if _, err := client.WorldState(context.Background(), "nope", "", "pc", now); err == nil {
		t.Fatal("expected an error for an unknown topic")
	}
}

func TestWorldStateCacheAndStale(t *testing.T) {
	var requests int32
	fail := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requests, 1)
		if fail {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, stateFixture)
	}))
	defer server.Close()

	client := NewStateClient(server.URL, "test", time.Minute)
	client.HTTP = server.Client()
	client.MaxStale = 10 * time.Minute
	now := time.Date(2026, 12, 4, 22, 30, 0, 0, time.UTC)

	if _, err := client.WorldState(context.Background(), "cetus", "", "pc", now); err != nil {
		t.Fatal(err)
	}
	if _, err := client.WorldState(context.Background(), "cetus", "", "pc", now.Add(30*time.Second)); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&requests); got != 1 {
		t.Fatalf("expected one request, got %d", got)
	}

	fail = true
	result, err := client.WorldState(context.Background(), "cetus", "", "pc", now.Add(2*time.Minute))
	if err != nil || !result.Stale {
		t.Fatalf("expected a stale result, stale=%t err=%v", result.Stale, err)
	}
	if _, err := client.WorldState(context.Background(), "cetus", "", "pc", now.Add(20*time.Minute)); err == nil {
		t.Fatal("expected an error after the stale window")
	}
}

func TestWorldStatePlatforms(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, stateFixture)
	}))
	defer server.Close()

	for platform, want := range map[string]string{"xbox": "/xb1", "switch": "/swi"} {
		client := NewStateClient(server.URL, "test", time.Minute)
		client.HTTP = server.Client()
		if _, err := client.WorldState(context.Background(), "cetus", "", platform, time.Now()); err != nil {
			t.Fatal(err)
		}
		if got := paths[len(paths)-1]; got != want {
			t.Fatalf("platform %q used %q, want %q", platform, got, want)
		}
	}

	client := NewStateClient(server.URL, "test", time.Minute)
	client.HTTP = server.Client()
	if _, err := client.WorldState(context.Background(), "cetus", "", "mobile", time.Now()); err == nil {
		t.Fatal("mobile should be rejected")
	}
}

func TestServiceVendor(t *testing.T) {
	now := time.Date(2026, 12, 4, 22, 30, 0, 0, time.UTC)
	source := func(ctx context.Context, title string) (string, string, error) {
		return catalogFixture, "1", nil
	}
	catalog := NewCatalogClient(source, time.Hour)
	server, _ := testStateServer(t, baroActiveFixture)
	state := NewStateClient(server.URL, "test", time.Minute)
	state.HTTP = server.Client()
	service := NewService("https://wiki.warframe.com", catalog, state)

	eleanor, err := service.Vendor(context.Background(), "Eleanor", "Elemental Vice", "pc", now)
	if err != nil {
		t.Fatal(err)
	}
	if eleanor.Name != "Eleanor" || eleanor.URL != "https://wiki.warframe.com/w/Eleanor" {
		t.Fatalf("unexpected vendor %#v", eleanor)
	}
	if len(eleanor.Offerings) != 1 || eleanor.Offerings[0].Cost[0].Amount != 50000 {
		t.Fatalf("unexpected offerings %#v", eleanor.Offerings)
	}
	if eleanor.Rotation == nil || eleanor.Rotation.Kind != "batch" {
		t.Fatalf("unexpected rotation %#v", eleanor.Rotation)
	}

	missingItem, err := service.Vendor(context.Background(), "Eleanor", "Nope", "pc", now)
	if err != nil {
		t.Fatal(err)
	}
	if len(missingItem.Offerings) != 0 || len(missingItem.Candidates) == 0 {
		t.Fatalf("unexpected missing item result %#v", missingItem)
	}

	unknown, err := service.Vendor(context.Background(), "Nope", "", "pc", now)
	if err != nil {
		t.Fatal(err)
	}
	if len(unknown.Candidates) == 0 {
		t.Fatalf("expected vendor candidates %#v", unknown)
	}

	baro, err := service.Vendor(context.Background(), "Baro", "", "pc", now)
	if err != nil {
		t.Fatal(err)
	}
	if baro.Live == nil || !baro.Live.Active || len(baro.Live.Inventory) != 2 {
		t.Fatalf("unexpected Baro stock %#v", baro.Live)
	}
	if baro.Live.Inventory[0].Name != "Primed Continuity" || baro.Live.Inventory[0].Ducats != 300 {
		t.Fatalf("unexpected Baro item %#v", baro.Live.Inventory[0])
	}

	varzia, err := service.Vendor(context.Background(), "Varzia", "", "pc", now)
	if err != nil {
		t.Fatal(err)
	}
	if varzia.Live == nil || !varzia.Live.Active || len(varzia.Live.Inventory) != 0 {
		t.Fatalf("unexpected Varzia live block %#v", varzia.Live)
	}
	if !strings.Contains(varzia.Live.Note, "catalog") {
		t.Fatalf("unexpected Varzia note %q", varzia.Live.Note)
	}

	darvo, err := service.Vendor(context.Background(), "Darvo", "", "pc", now)
	if err != nil {
		t.Fatal(err)
	}
	if darvo.Live == nil || darvo.Live.Deal == nil || darvo.Live.Deal.Item != "Ankyros" {
		t.Fatalf("unexpected Darvo deal %#v", darvo.Live)
	}
}

func TestServiceVendorEventNote(t *testing.T) {
	now := time.Date(2026, 12, 4, 22, 30, 0, 0, time.UTC)
	catalog := NewCatalogClient(func(ctx context.Context, title string) (string, string, error) {
		return catalogFixture, "1", nil
	}, time.Hour)
	service := NewService("https://wiki.warframe.com", catalog, nil)

	event, err := service.Vendor(context.Background(), "Event", "", "pc", now)
	if err != nil {
		t.Fatal(err)
	}
	if event.Availability != "event" || !strings.Contains(event.Note, "does not mean the event is live") {
		t.Fatalf("unexpected event vendor %#v", event)
	}
}
