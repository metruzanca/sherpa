package llm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type probeEmbedder struct {
	err   error
	calls int
}

func (p *probeEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	p.calls++
	if p.err != nil {
		return nil, p.err
	}
	vectors := make([][]float32, len(texts))
	for i := range texts {
		vectors[i] = []float32{1, 0, 0}
	}
	return vectors, nil
}

func (p *probeEmbedder) Dimensions() int { return 3 }
func (p *probeEmbedder) Model() string   { return "probe" }

func TestFetchCredits(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/credits" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"data":{"total_credits":25,"total_usage":15.1}}`)
	}))
	defer server.Close()

	credits, err := FetchCredits(context.Background(), "test", server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if credits.TotalCredits != 25 || credits.TotalUsage != 15.1 {
		t.Fatalf("credits = %+v", credits)
	}
}

func TestCheckProviderExhausted(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":{"total_credits":25,"total_usage":25}}`)
	}))
	defer server.Close()

	embedder := &probeEmbedder{}
	if _, err := CheckProvider(context.Background(), "test", server.URL, embedder); err == nil || !strings.Contains(err.Error(), "exhausted") {
		t.Fatalf("err = %v", err)
	}
	if embedder.calls != 0 {
		t.Fatal("embedding probe ran after the credits check failed")
	}
}

func TestCheckProviderFallsBackToEmbedding(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer server.Close()

	embedder := &probeEmbedder{}
	status, err := CheckProvider(context.Background(), "test", server.URL, embedder)
	if err != nil {
		t.Fatal(err)
	}
	if status.CheckedCredits || embedder.calls != 1 {
		t.Fatalf("status = %+v, calls = %d", status, embedder.calls)
	}
}

func TestCheckProviderReportsEmbeddingError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":{"total_credits":25,"total_usage":1}}`)
	}))
	defer server.Close()

	embedder := &probeEmbedder{err: errors.New("provider down")}
	if _, err := CheckProvider(context.Background(), "test", server.URL, embedder); err == nil || !strings.Contains(err.Error(), "embedding provider") {
		t.Fatalf("err = %v", err)
	}
}
