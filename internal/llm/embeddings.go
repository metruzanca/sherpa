package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

const embeddingBatchSize = 64

// Embedder turns text into vectors.
type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
	Dimensions() int
	Model() string
}

// EmbeddingClient calls OpenRouter's embeddings endpoint.
type EmbeddingClient struct {
	APIKey     string
	AppName    string
	AppURL     string
	ModelName  string
	BaseURL    string
	Dimension  int
	RetryDelay time.Duration
	HTTPClient *http.Client
}

type embeddingRequest struct {
	Model      string             `json:"model"`
	Input      []string           `json:"input"`
	Dimensions int                `json:"dimensions,omitempty"`
	Provider   *embeddingProvider `json:"provider,omitempty"`
}

type embeddingProvider struct {
	Sort           string `json:"sort,omitempty"`
	AllowFallbacks bool   `json:"allow_fallbacks,omitempty"`
}

type embeddingResponse struct {
	Data []struct {
		Embedding []float32 `json:"embedding"`
		Index     int       `json:"index"`
	} `json:"data"`
	Usage Usage `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Embed returns one vector per input text, preserving order.
func (c *EmbeddingClient) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if strings.TrimSpace(c.APIKey) == "" {
		return nil, fmt.Errorf("openrouter API key is empty")
	}
	if strings.TrimSpace(c.ModelName) == "" {
		return nil, fmt.Errorf("embedding model is empty")
	}
	if len(texts) == 0 {
		return nil, nil
	}

	out := make([][]float32, 0, len(texts))
	for start := 0; start < len(texts); start += embeddingBatchSize {
		end := start + embeddingBatchSize
		if end > len(texts) {
			end = len(texts)
		}
		vectors, err := c.embedBatch(ctx, texts[start:end])
		if err != nil {
			return nil, err
		}
		out = append(out, vectors...)
	}
	return out, nil
}

func (c *EmbeddingClient) embedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	body, err := json.Marshal(embeddingRequest{
		Model:      c.ModelName,
		Input:      texts,
		Dimensions: c.Dimension,
		Provider: &embeddingProvider{
			Sort:           "latency",
			AllowFallbacks: true,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("cannot encode embedding request: %w", err)
	}

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			delay := c.RetryDelay
			if delay <= 0 {
				delay = 750 * time.Millisecond
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(delay):
			}
		}
		vectors, retry, err := c.doEmbed(ctx, body, len(texts))
		if err == nil {
			return vectors, nil
		}
		lastErr = err
		if !retry {
			break
		}
	}
	return nil, lastErr
}

func (c *EmbeddingClient) doEmbed(ctx context.Context, body []byte, want int) ([][]float32, bool, error) {
	baseURL := strings.TrimRight(c.BaseURL, "/")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, false, fmt.Errorf("cannot create embedding request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("HTTP-Referer", c.AppURL)
	req.Header.Set("X-Title", c.AppName)

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, true, fmt.Errorf("openrouter embedding request failed: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, true, fmt.Errorf("cannot read embedding response: %w", err)
	}

	if resp.StatusCode >= http.StatusBadRequest {
		retry := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= http.StatusInternalServerError
		var apiErr embeddingResponse
		if json.Unmarshal(data, &apiErr) == nil && apiErr.Error != nil {
			return nil, retry, fmt.Errorf("openrouter embeddings: %s (status %d)", apiErr.Error.Message, resp.StatusCode)
		}
		return nil, retry, fmt.Errorf("openrouter embeddings: status %d: %s", resp.StatusCode, truncate(string(data), 300))
	}

	var parsed embeddingResponse
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, true, fmt.Errorf("cannot decode embedding response: %w", err)
	}
	if parsed.Error != nil {
		return nil, false, fmt.Errorf("openrouter embeddings: %s", parsed.Error.Message)
	}
	if len(parsed.Data) != want {
		return nil, true, fmt.Errorf("openrouter embeddings: wanted %d vectors, got %d", want, len(parsed.Data))
	}

	sort.Slice(parsed.Data, func(i, j int) bool { return parsed.Data[i].Index < parsed.Data[j].Index })
	vectors := make([][]float32, len(parsed.Data))
	for i := range parsed.Data {
		vectors[i] = parsed.Data[i].Embedding
		if c.Dimension > 0 && len(vectors[i]) != c.Dimension {
			return nil, false, fmt.Errorf("embedding has %d dimensions, expected %d", len(vectors[i]), c.Dimension)
		}
	}
	return vectors, false, nil
}

func (c *EmbeddingClient) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return http.DefaultClient
}

// Dimensions reports the configured vector size.
func (c *EmbeddingClient) Dimensions() int {
	if c.Dimension > 0 {
		return c.Dimension
	}
	return 1536
}

// Model reports the configured embedding model.
func (c *EmbeddingClient) Model() string {
	return c.ModelName
}
