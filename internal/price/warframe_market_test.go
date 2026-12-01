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

func TestPriceUsesTopFiveBuyOrders(t *testing.T) {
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
					{"platinum":51,"visible":true,"user":{"status":"ingame"}}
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

	result, err := client.Price(context.Background(), "Mirage Prime", "pc")
	if err != nil {
		t.Fatal(err)
	}
	if result.Item != "Mirage Prime Set" || result.Slug != "mirage_prime_set" {
		t.Fatalf("unexpected item: %+v", result)
	}
	if result.HighestBuy == nil || *result.HighestBuy != 46 {
		t.Fatalf("unexpected highest buy: %+v", result.HighestBuy)
	}
	if result.AverageBuy == nil || *result.AverageBuy != 44 {
		t.Fatalf("unexpected average buy: %+v", result.AverageBuy)
	}
	if len(result.BuyPrices) != 5 || result.BuyPrices[0] != 46 || result.BuyPrices[4] != 42 {
		t.Fatalf("unexpected buy prices: %+v", result.BuyPrices)
	}
	if result.BuyCount != 5 {
		t.Fatalf("unexpected buy count: %d", result.BuyCount)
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
			fmt.Fprint(w, `{"data":{"sell":[],"buy":[{"platinum":400,"visible":true,"user":{"status":"online"}}]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewWarframeMarket(server.URL, "https://warframe.market", "test", time.Minute)
	client.HTTP = server.Client()
	client.MinSpacing = 0

	for i := 0; i < 2; i++ {
		result, err := client.Price(context.Background(), "Arcane Energize", "pc")
		if err != nil {
			t.Fatal(err)
		}
		if result.HighestBuy == nil || *result.HighestBuy != 400 {
			t.Fatalf("unexpected highest buy: %+v", result.HighestBuy)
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
			fmt.Fprint(w, `{"data":[{"slug":"mirage_prime_set","i18n":{"en":{"name":"Mirage Prime Set"}}}]}`)
		case strings.Contains(target, "/v2/orders/item/mirage_prime_set/top"):
			platform = r.Header.Get("Platform")
			fmt.Fprint(w, `{"data":{"sell":[],"buy":[
				{"platinum":50,"visible":true,"user":{"status":"online"}},
				{"platinum":49,"visible":true,"user":{"status":"ingame"}}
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

	result, err := client.Price(context.Background(), "Mirage Prime", "pc")
	if err != nil {
		t.Fatal(err)
	}
	if result.HighestBuy == nil || *result.HighestBuy != 50 {
		t.Fatalf("unexpected proxy result: %+v", result)
	}
	if result.AverageBuy == nil || *result.AverageBuy != 49.5 {
		t.Fatalf("unexpected proxy average: %+v", result.AverageBuy)
	}
	if platform != "pc" {
		t.Fatalf("expected platform header on proxy request, got %q", platform)
	}
}
