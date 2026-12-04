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

func newTestMarket(server *httptest.Server) *WarframeMarket {
	client := NewWarframeMarket(server.URL, "https://warframe.market", "test", time.Minute)
	client.HTTP = server.Client()
	client.MinSpacing = 0
	return client
}

func TestPriceReturnsBothSides(t *testing.T) {
	var mu sync.Mutex
	itemRequests := 0
	bookRequests := 0
	platform := ""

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
		case "/v2/orders/item/mirage_prime_set":
			mu.Lock()
			bookRequests++
			platform = r.Header.Get("Platform")
			mu.Unlock()
			fmt.Fprint(w, `{"data":[
				{"type":"sell","platinum":50,"quantity":1,"perTrade":1,"visible":true,"user":{"status":"online"}},
				{"type":"sell","platinum":51,"quantity":1,"perTrade":1,"visible":true,"user":{"status":"ingame"}},
				{"type":"sell","platinum":48,"quantity":1,"perTrade":1,"visible":true,"user":{"status":"offline"}},
				{"type":"sell","platinum":49,"quantity":1,"perTrade":1,"visible":true,"user":{"status":"online"}},
				{"type":"sell","platinum":47,"quantity":1,"perTrade":1,"visible":true,"user":{"status":"online"}},
				{"type":"sell","platinum":53,"quantity":1,"perTrade":1,"visible":true,"user":{"status":"online"}},
				{"type":"buy","platinum":46,"quantity":1,"perTrade":1,"visible":true,"user":{"status":"online"}},
				{"type":"buy","platinum":45,"quantity":1,"perTrade":1,"visible":true,"user":{"status":"ingame"}},
				{"type":"buy","platinum":90,"quantity":1,"perTrade":1,"visible":true,"user":{"status":"offline"}},
				{"type":"buy","platinum":44,"quantity":1,"perTrade":1,"visible":true,"user":{"status":"online"}},
				{"type":"buy","platinum":43,"quantity":1,"perTrade":1,"visible":true,"user":{"status":"online"}},
				{"type":"buy","platinum":42,"quantity":1,"perTrade":1,"visible":true,"user":{"status":"online"}}
			]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := newTestMarket(server)
	result, err := client.Price(context.Background(), "Mirage Prime", "pc", VariantFilter{})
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
	if variant.Sell.Best == nil || variant.Sell.Best.Platinum != 47 || variant.Sell.Best.Unit != 47 || variant.Sell.Best.PerTrade != 1 {
		t.Fatalf("unexpected lowest sell: %+v", variant.Sell)
	}
	if variant.Sell.AverageUnit == nil || *variant.Sell.AverageUnit != 50 {
		t.Fatalf("unexpected sell average: %+v", variant.Sell)
	}
	if variant.Sell.Count != 5 {
		t.Fatalf("unexpected sell count: %d", variant.Sell.Count)
	}
	if variant.Buy.Best == nil || variant.Buy.Best.Platinum != 46 || variant.Buy.Best.Unit != 46 {
		t.Fatalf("unexpected highest buy: %+v", variant.Buy)
	}
	if variant.Buy.AverageUnit == nil || *variant.Buy.AverageUnit != 44 {
		t.Fatalf("unexpected buy average: %+v", variant.Buy)
	}
	if variant.Spread == nil || *variant.Spread != 1 {
		t.Fatalf("unexpected spread: %+v", variant.Spread)
	}
	if variant.SpreadPercent == nil || *variant.SpreadPercent != 2.1 {
		t.Fatalf("unexpected spread percent: %+v", variant.SpreadPercent)
	}

	mu.Lock()
	gotItems, gotBooks, gotPlatform := itemRequests, bookRequests, platform
	mu.Unlock()
	if gotItems != 1 || gotBooks != 1 || gotPlatform != "pc" {
		t.Fatalf("unexpected requests: items=%d books=%d platform=%q", gotItems, gotBooks, gotPlatform)
	}
}

func TestPriceBulkUsesUnitPrice(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/items":
			fmt.Fprint(w, `{"data":[{"id":"a","slug":"aquapulmo","bulkTradable":true,"subtypes":["basic","adorned","magnificent"],"i18n":{"en":{"name":"Aquapulmo"}}}]}`)
		case "/v2/orders/item/aquapulmo":
			fmt.Fprint(w, `{"data":[
				{"type":"sell","platinum":14,"quantity":30,"perTrade":6,"subtype":"basic","visible":true,"user":{"status":"online"}},
				{"type":"sell","platinum":18,"quantity":12,"perTrade":6,"subtype":"basic","visible":true,"user":{"status":"online"}},
				{"type":"sell","platinum":30,"quantity":3,"perTrade":1,"subtype":"basic","visible":true,"user":{"status":"online"}},
				{"type":"buy","platinum":12,"quantity":84,"perTrade":6,"subtype":"basic","visible":true,"user":{"status":"online"}},
				{"type":"sell","platinum":19,"quantity":18,"perTrade":6,"subtype":"adorned","visible":true,"user":{"status":"online"}},
				{"type":"buy","platinum":2,"quantity":18,"perTrade":1,"subtype":"adorned","visible":true,"user":{"status":"online"}},
				{"type":"sell","platinum":23,"quantity":36,"perTrade":6,"subtype":"magnificent","visible":true,"user":{"status":"online"}}
			]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := newTestMarket(server)
	result, err := client.Price(context.Background(), "Aquapulmo", "pc", VariantFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if !result.BulkTradable {
		t.Fatal("expected the bulk flag")
	}
	if len(result.Variants) != 3 {
		t.Fatalf("expected three subtypes, got %+v", result.Variants)
	}
	basic := result.Variants[0]
	if basic.Subtype != "basic" {
		t.Fatalf("expected basic first: %+v", basic)
	}
	if basic.Sell.Best == nil || basic.Sell.Best.Platinum != 14 || basic.Sell.Best.PerTrade != 6 || basic.Sell.Best.Unit != 2.33 {
		t.Fatalf("unexpected basic sell: %+v", basic.Sell)
	}
	if basic.Sell.AverageUnit == nil || *basic.Sell.AverageUnit != 2.67 {
		t.Fatalf("unexpected basic average: %+v", basic.Sell.AverageUnit)
	}
	if basic.Sell.Single == nil || basic.Sell.Single.Unit != 30 {
		t.Fatalf("expected a single-unit listing: %+v", basic.Sell.Single)
	}
	if basic.Sell.Count != 3 {
		t.Fatalf("unexpected basic count: %d", basic.Sell.Count)
	}
	if basic.Buy.Best == nil || basic.Buy.Best.Unit != 2 {
		t.Fatalf("unexpected basic buy: %+v", basic.Buy)
	}

	filtered, err := client.Price(context.Background(), "Aquapulmo", "pc", VariantFilter{Subtype: "adorned"})
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered.Variants) != 1 || filtered.Variants[0].Subtype != "adorned" {
		t.Fatalf("unexpected subtype filter: %+v", filtered.Variants)
	}
}

func TestPriceSculptureDefaultsToFilled(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/items":
			fmt.Fprint(w, `{"data":[{"id":"a","slug":"ayatan_anasa_sculpture","bulkTradable":true,"maxAmberStars":2,"maxCyanStars":2,"i18n":{"en":{"name":"Ayatan Anasa Sculpture"}}}]}`)
		case "/v2/orders/item/ayatan_anasa_sculpture":
			fmt.Fprint(w, `{"data":[
				{"type":"sell","platinum":8,"quantity":30,"perTrade":1,"amberStars":2,"cyanStars":2,"visible":true,"user":{"status":"online"}},
				{"type":"sell","platinum":40,"quantity":5,"perTrade":5,"amberStars":2,"cyanStars":2,"visible":true,"user":{"status":"online"}},
				{"type":"buy","platinum":6,"quantity":12,"perTrade":1,"amberStars":2,"cyanStars":2,"visible":true,"user":{"status":"online"}},
				{"type":"sell","platinum":150,"quantity":5,"perTrade":1,"amberStars":0,"cyanStars":0,"visible":true,"user":{"status":"online"}},
				{"type":"buy","platinum":3,"quantity":98,"perTrade":1,"amberStars":0,"cyanStars":0,"visible":true,"user":{"status":"online"}}
			]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := newTestMarket(server)
	result, err := client.Price(context.Background(), "Ayatan Anasa Sculpture", "pc", VariantFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Variants) != 1 {
		t.Fatalf("expected only the filled variant, got %+v", result.Variants)
	}
	filled := result.Variants[0]
	if filled.AmberStars == nil || *filled.AmberStars != 2 || filled.CyanStars == nil || *filled.CyanStars != 2 {
		t.Fatalf("expected a fully filled sculpture: %+v", filled)
	}
	if filled.Sell.Best == nil || filled.Sell.Best.Unit != 8 || filled.Sell.AverageUnit == nil || *filled.Sell.AverageUnit != 8 {
		t.Fatalf("unexpected filled price: %+v", filled.Sell)
	}

	zero := 0
	unfilled, err := client.Price(context.Background(), "Ayatan Anasa Sculpture", "pc", VariantFilter{AmberStars: &zero, CyanStars: &zero})
	if err != nil {
		t.Fatal(err)
	}
	if len(unfilled.Variants) != 1 || unfilled.Variants[0].Sell.Best == nil || unfilled.Variants[0].Sell.Best.Unit != 150 {
		t.Fatalf("unexpected unfilled result: %+v", unfilled.Variants)
	}

	one := 1
	empty, err := client.Price(context.Background(), "Ayatan Anasa Sculpture", "pc", VariantFilter{AmberStars: &one, CyanStars: &one})
	if err != nil {
		t.Fatal(err)
	}
	if empty.Note == "" {
		t.Fatalf("expected a no-orders note: %+v", empty)
	}
	if empty.Variants[0].AmberStars == nil || *empty.Variants[0].AmberStars != 1 {
		t.Fatalf("expected the requested variant: %+v", empty.Variants[0])
	}
}

func TestPriceRankedDefaultsToZeroAndMax(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/items":
			fmt.Fprint(w, `{"data":[{"id":"a","slug":"primed_continuity","maxRank":10,"i18n":{"en":{"name":"Primed Continuity"}}}]}`)
		case "/v2/orders/item/primed_continuity":
			fmt.Fprint(w, `{"data":[
				{"type":"sell","platinum":18,"quantity":1,"perTrade":1,"rank":0,"visible":true,"user":{"status":"online"}},
				{"type":"sell","platinum":20,"quantity":1,"perTrade":1,"rank":0,"visible":true,"user":{"status":"online"}},
				{"type":"buy","platinum":12,"quantity":1,"perTrade":1,"rank":0,"visible":true,"user":{"status":"online"}},
				{"type":"sell","platinum":40,"quantity":1,"perTrade":1,"rank":5,"visible":true,"user":{"status":"online"}},
				{"type":"sell","platinum":75,"quantity":1,"perTrade":1,"rank":10,"visible":true,"user":{"status":"online"}},
				{"type":"sell","platinum":80,"quantity":1,"perTrade":1,"rank":10,"visible":true,"user":{"status":"online"}},
				{"type":"buy","platinum":41,"quantity":1,"perTrade":1,"rank":10,"visible":true,"user":{"status":"online"}}
			]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := newTestMarket(server)
	result, err := client.Price(context.Background(), "Primed Continuity", "pc", VariantFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Variants) != 2 {
		t.Fatalf("expected rank 0 and max, got %+v", result.Variants)
	}
	if result.Variants[0].Rank == nil || *result.Variants[0].Rank != 0 || result.Variants[0].Sell.Best.Unit != 18 {
		t.Fatalf("unexpected rank 0: %+v", result.Variants[0])
	}
	if result.Variants[1].Rank == nil || *result.Variants[1].Rank != 10 || result.Variants[1].Sell.Best.Unit != 75 {
		t.Fatalf("unexpected rank 10: %+v", result.Variants[1])
	}

	rank := 5
	filtered, err := client.Price(context.Background(), "Primed Continuity", "pc", VariantFilter{Rank: &rank})
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered.Variants) != 1 || filtered.Variants[0].Rank == nil || *filtered.Variants[0].Rank != 5 {
		t.Fatalf("unexpected rank filter: %+v", filtered.Variants)
	}

	bad := 11
	if _, err := client.Price(context.Background(), "Primed Continuity", "pc", VariantFilter{Rank: &bad}); err == nil {
		t.Fatal("expected an out-of-range rank error")
	}
}

func TestPriceReturnsSubtypes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/items":
			fmt.Fprint(w, `{"data":[{"id":"a","slug":"axi_a1_relic","bulkTradable":true,"subtypes":["intact","exceptional","flawless","radiant"],"i18n":{"en":{"name":"Axi A1 Relic"}}}]}`)
		case "/v2/orders/item/axi_a1_relic":
			fmt.Fprint(w, `{"data":[
				{"type":"sell","platinum":14,"quantity":5,"perTrade":1,"subtype":"intact","visible":true,"user":{"status":"online"}},
				{"type":"buy","platinum":1,"quantity":50,"perTrade":1,"subtype":"intact","visible":true,"user":{"status":"online"}},
				{"type":"sell","platinum":30,"quantity":1,"perTrade":1,"subtype":"radiant","visible":true,"user":{"status":"online"}}
			]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := newTestMarket(server)
	result, err := client.Price(context.Background(), "Axi A1 Relic", "pc", VariantFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Variants) != 2 {
		t.Fatalf("expected the two subtypes with orders, got %+v", result.Variants)
	}
	if result.Variants[0].Subtype != "intact" || result.Variants[1].Subtype != "radiant" {
		t.Fatalf("unexpected subtype order: %+v", result.Variants)
	}

	radiant, err := client.Price(context.Background(), "Axi A1 Relic", "pc", VariantFilter{Subtype: "radiant"})
	if err != nil {
		t.Fatal(err)
	}
	if len(radiant.Variants) != 1 || radiant.Variants[0].Subtype != "radiant" {
		t.Fatalf("unexpected radiant filter: %+v", radiant.Variants)
	}

	if _, err := client.Price(context.Background(), "Axi A1 Relic", "pc", VariantFilter{Subtype: "nope"}); err == nil {
		t.Fatal("expected an invalid subtype error")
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

	client := newTestMarket(server)
	result, err := client.Price(context.Background(), "Mirage", "pc", VariantFilter{})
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

func TestPriceCachesBook(t *testing.T) {
	var mu sync.Mutex
	bookRequests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/items":
			fmt.Fprint(w, `{"data":[{"id":"a","slug":"arcane_energize","maxRank":5,"bulkTradable":true,"i18n":{"en":{"name":"Arcane Energize"}}}]}`)
		case "/v2/orders/item/arcane_energize":
			mu.Lock()
			bookRequests++
			mu.Unlock()
			fmt.Fprint(w, `{"data":[
				{"type":"sell","platinum":500,"quantity":1,"perTrade":1,"rank":0,"visible":true,"user":{"status":"online"}},
				{"type":"buy","platinum":300,"quantity":1,"perTrade":1,"rank":0,"visible":true,"user":{"status":"online"}}
			]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := newTestMarket(server)
	for i := 0; i < 2; i++ {
		result, err := client.Price(context.Background(), "Arcane Energize", "pc", VariantFilter{})
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Variants) != 1 || result.Variants[0].Sell.Best == nil || result.Variants[0].Sell.Best.Platinum != 500 {
			t.Fatalf("unexpected sell: %+v", result.Variants)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if bookRequests != 1 {
		t.Fatalf("expected one book request, got %d", bookRequests)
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
		case strings.Contains(target, "/v2/orders/item/mirage_prime_set"):
			platform = r.Header.Get("Platform")
			fmt.Fprint(w, `{"data":[
				{"type":"sell","platinum":51,"quantity":1,"perTrade":1,"visible":true,"user":{"status":"online"}},
				{"type":"sell","platinum":50,"quantity":1,"perTrade":1,"visible":true,"user":{"status":"ingame"}},
				{"type":"buy","platinum":45,"quantity":1,"perTrade":1,"visible":true,"user":{"status":"online"}},
				{"type":"buy","platinum":44,"quantity":1,"perTrade":1,"visible":true,"user":{"status":"ingame"}}
			]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer proxy.Close()

	client := NewWarframeMarket("https://api.warframe.market", "https://warframe.market", "test", time.Minute)
	client.ProxyURL = proxy.URL
	client.HTTP = proxy.Client()
	client.MinSpacing = 0

	result, err := client.Price(context.Background(), "Mirage Prime", "pc", VariantFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Variants[0].Sell.Best == nil || result.Variants[0].Sell.Best.Unit != 50 {
		t.Fatalf("unexpected proxy result: %+v", result.Variants[0].Sell)
	}
	if result.Variants[0].Sell.AverageUnit == nil || *result.Variants[0].Sell.AverageUnit != 50.5 {
		t.Fatalf("unexpected proxy average: %+v", result.Variants[0].Sell.AverageUnit)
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
				{"type":"sell","platinum":10,"visible":true,"itemId":"a","subtype":"radiant","user":{"status":"online"}},
				{"type":"sell","platinum":12,"visible":true,"itemId":"a","subtype":"radiant","user":{"status":"ingame"}},
				{"type":"buy","platinum":8,"visible":true,"itemId":"a","user":{"status":"online"}},
				{"type":"sell","platinum":20,"visible":true,"itemId":"b","subtype":"intact","user":{"status":"online"}},
				{"type":"sell","platinum":22,"visible":true,"itemId":"b","subtype":"radiant","user":{"status":"online"}},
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

	client := newTestMarket(server)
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
	if result.Items[0].LowestSell != nil || result.Items[0].AverageSell != nil {
		t.Fatalf("mixed variants should not show a price: %+v", result.Items[0])
	}
	if result.Items[1].Item != "Arcane Avenger" || result.Items[1].Variant != "radiant" {
		t.Fatalf("expected a uniform radiant variant: %+v", result.Items[1])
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

func TestHistorySeparatesSubtypes(t *testing.T) {
	var mu sync.Mutex
	statsRequests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/items":
			fmt.Fprint(w, `{"data":[{"id":"a","slug":"axi_a1_relic","subtypes":["intact","radiant"],"i18n":{"en":{"name":"Axi A1 Relic"}}}]}`)
		case "/v1/items/axi_a1_relic/statistics":
			mu.Lock()
			statsRequests++
			mu.Unlock()
			fmt.Fprint(w, `{"payload":{"statistics_closed":{
				"48hours":[
					{"datetime":"2026-12-03T20:00:00Z","volume":10,"avg_price":14,"median":14,"moving_avg":14,"closed_price":14,"subtype":"intact"},
					{"datetime":"2026-12-03T20:00:00Z","volume":3,"avg_price":30,"median":30,"moving_avg":30,"closed_price":30,"subtype":"radiant"}
				],
				"90days":[]
			}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := newTestMarket(server)
	result, err := client.History(context.Background(), "Axi A1 Relic", "pc", VariantFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Variants) != 2 {
		t.Fatalf("expected two subtypes, got %+v", result.Variants)
	}
	if result.Variants[0].Subtype != "intact" || result.Variants[0].Volume48h != 10 || *result.Variants[0].Average48h != 14 {
		t.Fatalf("unexpected intact history: %+v", result.Variants[0])
	}
	if result.Variants[1].Subtype != "radiant" || result.Variants[1].Volume48h != 3 || *result.Variants[1].Average48h != 30 {
		t.Fatalf("unexpected radiant history: %+v", result.Variants[1])
	}

	radiant, err := client.History(context.Background(), "Axi A1 Relic", "pc", VariantFilter{Subtype: "radiant"})
	if err != nil {
		t.Fatal(err)
	}
	if len(radiant.Variants) != 1 || radiant.Variants[0].Subtype != "radiant" {
		t.Fatalf("unexpected radiant filter: %+v", radiant.Variants)
	}

	mu.Lock()
	defer mu.Unlock()
	if statsRequests != 1 {
		t.Fatalf("history cache refetched stats: %d", statsRequests)
	}
}

func TestHistorySeparatesStars(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/items":
			fmt.Fprint(w, `{"data":[{"id":"a","slug":"ayatan_anasa_sculpture","maxAmberStars":2,"maxCyanStars":2,"i18n":{"en":{"name":"Ayatan Anasa Sculpture"}}}]}`)
		case "/v1/items/ayatan_anasa_sculpture/statistics":
			fmt.Fprint(w, `{"payload":{"statistics_closed":{
				"48hours":[
					{"datetime":"2026-12-03T20:00:00Z","volume":8,"avg_price":8,"median":8,"moving_avg":8,"closed_price":8,"amber_stars":2,"cyan_stars":2},
					{"datetime":"2026-12-03T20:00:00Z","volume":1,"avg_price":150,"median":150,"moving_avg":150,"closed_price":150,"amber_stars":0,"cyan_stars":0}
				],
				"90days":[]
			}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := newTestMarket(server)
	result, err := client.History(context.Background(), "Ayatan Anasa Sculpture", "pc", VariantFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Variants) != 1 {
		t.Fatalf("expected only the filled variant, got %+v", result.Variants)
	}
	filled := result.Variants[0]
	if filled.AmberStars == nil || *filled.AmberStars != 2 || filled.Volume48h != 8 {
		t.Fatalf("unexpected filled history: %+v", filled)
	}

	zero := 0
	unfilled, err := client.History(context.Background(), "Ayatan Anasa Sculpture", "pc", VariantFilter{AmberStars: &zero, CyanStars: &zero})
	if err != nil {
		t.Fatal(err)
	}
	if len(unfilled.Variants) != 1 || unfilled.Variants[0].Volume48h != 1 || *unfilled.Variants[0].Average48h != 150 {
		t.Fatalf("unexpected unfilled history: %+v", unfilled.Variants)
	}
}
