package price

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPriceReturnsBothSides(t *testing.T) {
	var mu sync.Mutex
	itemRequests := 0
	orderRequests := 0
	platform := ""
	rankQuery := "missing"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/items":
			mu.Lock()
			itemRequests++
			mu.Unlock()
			fmt.Fprint(w, `{"data":[
				{"id":"a","slug":"mirage_prime_set","i18n":{"en":{"name":"Mirage Prime Set"}}},
				{"id":"b","slug":"mirage_prime_blueprint","i18n":{"en":{"name":"Mirage Prime Blueprint"}}}
			]}`)
		case "/v2/orders/item/mirage_prime_set/top":
			mu.Lock()
			orderRequests++
			platform = r.Header.Get("Platform")
			rankQuery = r.URL.Query().Get("rank")
			mu.Unlock()
			fmt.Fprint(w, `{"data":{
				"sell":[
					{"platinum":50,"visible":true,"user":{"status":"online"}},
					{"platinum":51,"visible":true,"user":{"status":"ingame"}},
					{"platinum":48,"visible":true,"user":{"status":"offline"}},
					{"platinum":49,"visible":true,"user":{"status":"online"}},
					{"platinum":47,"visible":true,"user":{"status":"online"}},
					{"platinum":53,"visible":true,"user":{"status":"online"}}
				],
				"buy":[
					{"platinum":46,"visible":true,"user":{"status":"online"}},
					{"platinum":45,"visible":true,"user":{"status":"ingame"}},
					{"platinum":48,"visible":true,"user":{"status":"offline"}},
					{"platinum":44,"visible":true,"user":{"status":"online"}},
					{"platinum":43,"visible":true,"user":{"status":"online"}},
					{"platinum":42,"visible":true,"user":{"status":"online"}},
					{"platinum":41,"visible":true,"user":{"status":"online"}}
				]
			}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewWarframeMarket(server.URL, "https://warframe.market", "test", time.Minute)
	client.HTTP = server.Client()
	client.MinSpacing = 0

	result, err := client.Price(context.Background(), "Mirage Prime", "pc", nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Item != "Mirage Prime Set" || result.Slug != "mirage_prime_set" {
		t.Fatalf("unexpected item: %+v", result)
	}
	if len(result.Variants) != 1 {
		t.Fatalf("expected one variant, got %+v", result.Variants)
	}
	variant := result.Variants[0]
	if variant.Rank != nil {
		t.Fatalf("unranked item should have no rank: %+v", variant.Rank)
	}
	if variant.Sell.Best == nil || *variant.Sell.Best != 47 {
		t.Fatalf("unexpected lowest sell: %+v", variant.Sell)
	}
	if variant.Sell.Average == nil || *variant.Sell.Average != 50 {
		t.Fatalf("unexpected sell average: %+v", variant.Sell)
	}
	if len(variant.Sell.Prices) != 5 || variant.Sell.Prices[0] != 47 || variant.Sell.Prices[4] != 53 {
		t.Fatalf("unexpected sell prices: %+v", variant.Sell.Prices)
	}
	if variant.Sell.Count != 5 {
		t.Fatalf("unexpected sell count: %d", variant.Sell.Count)
	}
	if variant.Buy.Best == nil || *variant.Buy.Best != 46 {
		t.Fatalf("unexpected highest buy: %+v", variant.Buy)
	}
	if variant.Buy.Average == nil || *variant.Buy.Average != 44 {
		t.Fatalf("unexpected buy average: %+v", variant.Buy)
	}
	if variant.Spread == nil || *variant.Spread != 1 {
		t.Fatalf("unexpected spread: %+v", variant.Spread)
	}
	if variant.SpreadPercent == nil || *variant.SpreadPercent != 2.1 {
		t.Fatalf("unexpected spread percent: %+v", variant.SpreadPercent)
	}
	if result.URL != "https://warframe.market/items/mirage_prime_set" {
		t.Fatalf("unexpected URL %q", result.URL)
	}

	mu.Lock()
	gotItemRequests, gotOrderRequests, gotPlatform := itemRequests, orderRequests, platform
	mu.Unlock()
	if gotItemRequests != 1 || gotOrderRequests != 1 || gotPlatform != "pc" {
		t.Fatalf("unexpected requests: items=%d orders=%d platform=%q", gotItemRequests, gotOrderRequests, gotPlatform)
	}
	if rankQuery != "" {
		t.Fatalf("unranked item sent a rank query: %q", rankQuery)
	}
}

func TestPriceRankedReturnsZeroAndMax(t *testing.T) {
	var mu sync.Mutex
	ranks := make([]string, 0, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/items":
			fmt.Fprint(w, `{"data":[
				{"id":"a","slug":"primed_continuity","maxRank":10,"i18n":{"en":{"name":"Primed Continuity"}}}
			]}`)
		case "/v2/orders/item/primed_continuity/top":
			rank := r.URL.Query().Get("rank")
			mu.Lock()
			ranks = append(ranks, rank)
			mu.Unlock()
			switch rank {
			case "0":
				fmt.Fprint(w, `{"data":{"sell":[
					{"platinum":18,"visible":true,"user":{"status":"online"}},
					{"platinum":20,"visible":true,"user":{"status":"online"}}
				],"buy":[{"platinum":12,"visible":true,"user":{"status":"online"}}]}}`)
			case "10":
				fmt.Fprint(w, `{"data":{"sell":[
					{"platinum":75,"visible":true,"user":{"status":"online"}},
					{"platinum":80,"visible":true,"user":{"status":"online"}}
				],"buy":[{"platinum":41,"visible":true,"user":{"status":"online"}}]}}`)
			default:
				http.NotFound(w, r)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewWarframeMarket(server.URL, "https://warframe.market", "test", time.Minute)
	client.HTTP = server.Client()
	client.MinSpacing = 0

	result, err := client.Price(context.Background(), "Primed Continuity", "pc", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Variants) != 2 {
		t.Fatalf("expected rank 0 and max rank, got %+v", result.Variants)
	}
	if result.Variants[0].Rank == nil || *result.Variants[0].Rank != 0 {
		t.Fatalf("expected rank 0 first: %+v", result.Variants[0].Rank)
	}
	if result.Variants[0].Sell.Best == nil || *result.Variants[0].Sell.Best != 18 {
		t.Fatalf("unexpected rank 0 sell: %+v", result.Variants[0].Sell)
	}
	if result.Variants[1].Rank == nil || *result.Variants[1].Rank != 10 {
		t.Fatalf("expected rank 10 second: %+v", result.Variants[1].Rank)
	}
	if result.Variants[1].Sell.Best == nil || *result.Variants[1].Sell.Best != 75 {
		t.Fatalf("unexpected rank 10 sell: %+v", result.Variants[1].Sell)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(ranks) != 2 || ranks[0] != "0" || ranks[1] != "10" {
		t.Fatalf("unexpected rank requests %v", ranks)
	}
}

func TestPriceReturnsCandidates(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/v2/items" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"data":[
			{"id":"a","slug":"mirage_prime_set","i18n":{"en":{"name":"Mirage Prime Set"}}},
			{"id":"b","slug":"mirage_prime_blueprint","i18n":{"en":{"name":"Mirage Prime Blueprint"}}}
		]}`)
	}))
	defer server.Close()

	client := NewWarframeMarket(server.URL, "https://warframe.market", "test", time.Minute)
	client.HTTP = server.Client()
	client.MinSpacing = 0

	result, err := client.Price(context.Background(), "Mirage", "pc", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Candidates) != 2 {
		t.Fatalf("expected two candidates, got %#v", result.Candidates)
	}
	if result.Candidates[0] != "Mirage Prime Blueprint" || result.Candidates[1] != "Mirage Prime Set" {
		t.Fatalf("unexpected candidates: %#v", result.Candidates)
	}
}

func TestPriceCachesOrders(t *testing.T) {
	var mu sync.Mutex
	orderRequests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/items":
			fmt.Fprint(w, `{"data":[{"id":"a","slug":"arcane_energize","i18n":{"en":{"name":"Arcane Energize"}}}]}`)
		case "/v2/orders/item/arcane_energize/top":
			mu.Lock()
			orderRequests++
			mu.Unlock()
			fmt.Fprint(w, `{"data":{"sell":[{"platinum":500,"visible":true,"user":{"status":"online"}}],"buy":[{"platinum":300,"visible":true,"user":{"status":"online"}}]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewWarframeMarket(server.URL, "https://warframe.market", "test", time.Minute)
	client.HTTP = server.Client()
	client.MinSpacing = 0

	for i := 0; i < 2; i++ {
		result, err := client.Price(context.Background(), "Arcane Energize", "pc", nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Variants) != 1 || result.Variants[0].Sell.Best == nil || *result.Variants[0].Sell.Best != 500 {
			t.Fatalf("unexpected sell: %+v", result.Variants)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if orderRequests != 1 {
		t.Fatalf("expected one order request, got %d", orderRequests)
	}
}

func TestPriceUsesProxy(t *testing.T) {
	var platform string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target := r.URL.Query().Get("url")
		if !strings.HasPrefix(target, "https://api.warframe.market/") {
			http.Error(w, "bad target", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(target, "/v2/items"):
			fmt.Fprint(w, `{"data":[{"id":"a","slug":"mirage_prime_set","i18n":{"en":{"name":"Mirage Prime Set"}}}]}`)
		case strings.Contains(target, "/v2/orders/item/mirage_prime_set/top"):
			platform = r.Header.Get("Platform")
			fmt.Fprint(w, `{"data":{"sell":[
				{"platinum":51,"visible":true,"user":{"status":"online"}},
				{"platinum":50,"visible":true,"user":{"status":"ingame"}}
			],"buy":[
				{"platinum":45,"visible":true,"user":{"status":"online"}},
				{"platinum":44,"visible":true,"user":{"status":"ingame"}}
			]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer proxy.Close()

	client := NewWarframeMarket("https://api.warframe.market", "https://warframe.market", "test", time.Minute)
	client.ProxyURL = proxy.URL
	client.HTTP = proxy.Client()
	client.MinSpacing = 0

	result, err := client.Price(context.Background(), "Mirage Prime", "pc", nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Variants[0].Sell.Best == nil || *result.Variants[0].Sell.Best != 50 {
		t.Fatalf("unexpected proxy result: %+v", result.Variants[0].Sell)
	}
	if result.Variants[0].Sell.Average == nil || *result.Variants[0].Sell.Average != 50.5 {
		t.Fatalf("unexpected proxy average: %+v", result.Variants[0].Sell.Average)
	}
	if platform != "pc" {
		t.Fatalf("expected platform header on proxy request, got %q", platform)
	}
}

func TestActivityRanksByVolume(t *testing.T) {
	var mu sync.Mutex
	statsRequests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/v2/items":
			fmt.Fprint(w, `{"data":[
				{"id":"a","slug":"arcane_avenger","i18n":{"en":{"name":"Arcane Avenger"}}},
				{"id":"b","slug":"blind_rage","i18n":{"en":{"name":"Blind Rage"}}},
				{"id":"c","slug":"lavos_prime_set","i18n":{"en":{"name":"Lavos Prime Set"}}}
			]}`)
		case r.URL.Path == "/v2/orders/recent":
			fmt.Fprint(w, `{"data":[
				{"type":"sell","platinum":10,"visible":true,"itemId":"a","user":{"status":"online"}},
				{"type":"sell","platinum":12,"visible":true,"itemId":"a","user":{"status":"ingame"}},
				{"type":"buy","platinum":8,"visible":true,"itemId":"a","user":{"status":"online"}},
				{"type":"sell","platinum":20,"visible":true,"itemId":"b","user":{"status":"online"}},
				{"type":"sell","platinum":22,"visible":true,"itemId":"b","user":{"status":"online"}},
				{"type":"buy","platinum":5,"visible":true,"itemId":"c","user":{"status":"online"}}
			]}`)
		case strings.HasPrefix(r.URL.Path, "/v1/items/") && strings.HasSuffix(r.URL.Path, "/statistics"):
			mu.Lock()
			statsRequests++
			mu.Unlock()
			volume := 0
			switch {
			case strings.Contains(r.URL.Path, "arcane_avenger"):
				volume = 100
			case strings.Contains(r.URL.Path, "blind_rage"):
				volume = 300
			default:
				volume = 5
			}
			fmt.Fprintf(w, `{"payload":{"statistics_closed":{"48hours":[{"datetime":"2026-12-03T20:00:00Z","volume":%d,"avg_price":10,"median":10,"moving_avg":10,"closed_price":10}],"90days":[]}}}`, volume)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewWarframeMarket(server.URL, "https://warframe.market", "test", time.Minute)
	client.HTTP = server.Client()
	client.MinSpacing = 0

	result, err := client.Activity(context.Background(), "pc", 2)
	if err != nil {
		t.Fatal(err)
	}
	if result.OrdersScanned != 6 {
		t.Fatalf("unexpected scanned count: %d", result.OrdersScanned)
	}
	if len(result.Items) != 2 {
		t.Fatalf("expected two items, got %+v", result.Items)
	}
	if result.Items[0].Item != "Blind Rage" || result.Items[0].Volume48h == nil || *result.Items[0].Volume48h != 300 {
		t.Fatalf("expected Blind Rage first by volume: %+v", result.Items)
	}
	if result.Items[1].Item != "Arcane Avenger" || result.Items[1].Volume48h == nil || *result.Items[1].Volume48h != 100 {
		t.Fatalf("expected Arcane Avenger second: %+v", result.Items)
	}
	if result.Items[1].LowestSell == nil || *result.Items[1].LowestSell != 10 {
		t.Fatalf("unexpected activity sell price: %+v", result.Items[1])
	}
	if result.Items[1].AverageSell == nil || *result.Items[1].AverageSell != 11 {
		t.Fatalf("unexpected activity average: %+v", result.Items[1])
	}

	mu.Lock()
	firstStatsRequests := statsRequests
	mu.Unlock()
	if _, err := client.Activity(context.Background(), "pc", 2); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if statsRequests != firstStatsRequests {
		t.Fatalf("activity cache refetched stats: %d -> %d", firstStatsRequests, statsRequests)
	}
}

func TestHistoryReportsVolumeAndRanks(t *testing.T) {
	var mu sync.Mutex
	statsRequests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/items":
			fmt.Fprint(w, `{"data":[{"id":"a","slug":"primed_continuity","maxRank":10,"i18n":{"en":{"name":"Primed Continuity"}}}]}`)
		case "/v1/items/primed_continuity/statistics":
			mu.Lock()
			statsRequests++
			mu.Unlock()
			fmt.Fprint(w, `{"payload":{"statistics_closed":{
				"48hours":[
					{"datetime":"2026-12-01T22:00:00Z","volume":10,"avg_price":20,"median":20,"moving_avg":19,"closed_price":20,"mod_rank":0},
					{"datetime":"2026-12-03T20:00:00Z","volume":5,"avg_price":22,"median":22,"moving_avg":21,"closed_price":22,"mod_rank":0},
					{"datetime":"2026-12-03T20:00:00Z","volume":2,"avg_price":80,"median":80,"moving_avg":78,"closed_price":80,"mod_rank":10}
				],
				"90days":[
					{"datetime":"2026-11-24T00:00:00Z","volume":1,"avg_price":10,"median":10,"mod_rank":0},
					{"datetime":"2026-11-25T00:00:00Z","volume":1,"avg_price":11,"median":11,"mod_rank":0},
					{"datetime":"2026-11-26T00:00:00Z","volume":1,"avg_price":12,"median":12,"mod_rank":0},
					{"datetime":"2026-11-27T00:00:00Z","volume":1,"avg_price":13,"median":13,"mod_rank":0},
					{"datetime":"2026-11-28T00:00:00Z","volume":1,"avg_price":14,"median":14,"mod_rank":0},
					{"datetime":"2026-11-29T00:00:00Z","volume":1,"avg_price":15,"median":15,"mod_rank":0},
					{"datetime":"2026-11-30T00:00:00Z","volume":1,"avg_price":16,"median":16,"mod_rank":0},
					{"datetime":"2026-12-01T00:00:00Z","volume":1,"avg_price":17,"median":17,"mod_rank":0},
					{"datetime":"2026-12-02T00:00:00Z","volume":1,"avg_price":18,"median":18,"mod_rank":0},
					{"datetime":"2026-12-03T00:00:00Z","volume":1,"avg_price":19,"median":19,"mod_rank":0}
				]
			}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewWarframeMarket(server.URL, "https://warframe.market", "test", time.Minute)
	client.HTTP = server.Client()
	client.MinSpacing = 0

	result, err := client.History(context.Background(), "Primed Continuity", "pc", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Variants) != 2 {
		t.Fatalf("expected rank 0 and max rank, got %+v", result.Variants)
	}
	zero := result.Variants[0]
	if zero.Rank == nil || *zero.Rank != 0 {
		t.Fatalf("expected rank 0 first: %+v", zero)
	}
	if zero.Volume48h != 15 || zero.Volume90d != 10 {
		t.Fatalf("unexpected volumes: %+v", zero)
	}
	if zero.Average48h == nil || *zero.Average48h != 20.7 {
		t.Fatalf("unexpected weighted average: %+v", zero.Average48h)
	}
	if zero.LatestMedian == nil || *zero.LatestMedian != 22 {
		t.Fatalf("unexpected latest median: %+v", zero.LatestMedian)
	}
	if zero.Change7dPercent == nil || *zero.Change7dPercent != 45.5 {
		t.Fatalf("unexpected 7d change: %+v", zero.Change7dPercent)
	}
	if result.Variants[1].Rank == nil || *result.Variants[1].Rank != 10 || result.Variants[1].Volume48h != 2 {
		t.Fatalf("unexpected max rank history: %+v", result.Variants[1])
	}

	if _, err := client.History(context.Background(), "Primed Continuity", "pc", nil); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if statsRequests != 1 {
		t.Fatalf("history cache refetched stats: %d", statsRequests)
	}
}
