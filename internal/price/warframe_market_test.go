package price

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPriceResolvesSetAndComputesPrices(t *testing.T) {
	var mu sync.Mutex
	itemRequests := 0
	orderRequests := 0
	platform := ""

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/items":
			mu.Lock()
			itemRequests++
			mu.Unlock()
			fmt.Fprint(w, `{"data":[
				{"slug":"mirage_prime_set","i18n":{"en":{"name":"Mirage Prime Set"}}},
				{"slug":"mirage_prime_blueprint","i18n":{"en":{"name":"Mirage Prime Blueprint"}}},
				{"slug":"arcane_energize","i18n":{"en":{"name":"Arcane Energize"}}}
			]}`)
		case "/v2/orders/item/mirage_prime_set/top":
			mu.Lock()
			orderRequests++
			platform = r.Header.Get("Platform")
			mu.Unlock()
			fmt.Fprint(w, `{"data":{
				"sell":[
					{"platinum":50,"visible":true,"user":{"status":"online"}},
					{"platinum":51,"visible":true,"user":{"status":"ingame"}},
					{"platinum":40,"visible":false,"user":{"status":"online"}},
					{"platinum":49,"visible":true,"user":{"status":"offline"}}
				],
				"buy":[
					{"platinum":46,"visible":true,"user":{"status":"online"}},
					{"platinum":45,"visible":true,"user":{"status":"ingame"}},
					{"platinum":48,"visible":true,"user":{"status":"offline"}}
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

	result, err := client.Price(context.Background(), "Mirage Prime", "pc")
	if err != nil {
		t.Fatal(err)
	}
	if result.Item != "Mirage Prime Set" || result.Slug != "mirage_prime_set" {
		t.Fatalf("unexpected item: %+v", result)
	}
	if result.LowestSell == nil || *result.LowestSell != 50 {
		t.Fatalf("unexpected lowest sell: %+v", result.LowestSell)
	}
	if result.HighestBuy == nil || *result.HighestBuy != 46 {
		t.Fatalf("unexpected highest buy: %+v", result.HighestBuy)
	}
	if result.SellCount != 2 || result.BuyCount != 2 {
		t.Fatalf("unexpected counts: %+v", result)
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
}

func TestPriceReturnsCandidates(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/v2/items" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"data":[
			{"slug":"mirage_prime_set","i18n":{"en":{"name":"Mirage Prime Set"}}},
			{"slug":"mirage_prime_blueprint","i18n":{"en":{"name":"Mirage Prime Blueprint"}}}
		]}`)
	}))
	defer server.Close()

	client := NewWarframeMarket(server.URL, "https://warframe.market", "test", time.Minute)
	client.HTTP = server.Client()
	client.MinSpacing = 0

	result, err := client.Price(context.Background(), "Mirage", "pc")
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
			fmt.Fprint(w, `{"data":[{"slug":"arcane_energize","i18n":{"en":{"name":"Arcane Energize"}}}]}`)
		case "/v2/orders/item/arcane_energize/top":
			mu.Lock()
			orderRequests++
			mu.Unlock()
			fmt.Fprint(w, `{"data":{"sell":[{"platinum":400,"visible":true,"user":{"status":"online"}}],"buy":[]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewWarframeMarket(server.URL, "https://warframe.market", "test", time.Minute)
	client.HTTP = server.Client()
	client.MinSpacing = 0

	for i := 0; i < 2; i++ {
		if _, err := client.Price(context.Background(), "Arcane Energize", "pc"); err != nil {
			t.Fatal(err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if orderRequests != 1 {
		t.Fatalf("expected one order request, got %d", orderRequests)
	}
}

func TestMarketSlugCandidates(t *testing.T) {
	cases := map[string][]string{
		"Mirage Prime":           {"mirage_prime_set", "mirage_prime"},
		"Mirage Prime Blueprint": {"mirage_prime_blueprint"},
		"Cobra & Crane Prime":    {"cobra_and_crane_prime_set", "cobra_and_crane_prime"},
		"Arcane Energize":        {"arcane_energize_set", "arcane_energize"},
	}
	for input, want := range cases {
		got := marketSlugCandidates(input)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("marketSlugCandidates(%q) = %#v, want %#v", input, got, want)
		}
	}
}

func TestPriceJinaFallback(t *testing.T) {
	blocked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "blocked", http.StatusForbidden)
	}))
	defer blocked.Close()

	jina := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "mirage_prime_set") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, `Title: 

URL Source: https://api.warframe.market/v2/orders/item/mirage_prime_set/top

Markdown Content:
{"data":{"sell":[{"platinum":50,"visible":true,"user":{"status":"online"}}],"buy":[{"platinum":46,"visible":true,"user":{"status":"online"}}]}}`)
	}))
	defer jina.Close()

	client := NewWarframeMarket(blocked.URL, "https://warframe.market", "test", time.Minute)
	client.JinaURL = jina.URL + "/"
	client.JinaFallback = true
	client.MinSpacing = 0

	result, err := client.Price(context.Background(), "Mirage Prime", "pc")
	if err != nil {
		t.Fatal(err)
	}
	if result.Item != "Mirage Prime Set" || result.LowestSell == nil || *result.LowestSell != 50 {
		t.Fatalf("unexpected fallback result: %+v", result)
	}
	if result.HighestBuy == nil || *result.HighestBuy != 46 {
		t.Fatalf("unexpected fallback buy: %+v", result.HighestBuy)
	}
	if result.URL != "https://warframe.market/items/mirage_prime_set" {
		t.Fatalf("unexpected URL %q", result.URL)
	}
}
