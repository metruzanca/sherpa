package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ErrCreditsUnsupported reports a proxy or base URL that does not expose the
// credits endpoint. The caller can fall back to an embedding probe.
var ErrCreditsUnsupported = errors.New("credits endpoint is not available")

// Credits is the OpenRouter account balance behind one key.
type Credits struct {
	TotalCredits float64 `json:"total_credits"`
	TotalUsage   float64 `json:"total_usage"`
}

// FetchCredits reads the account balance for a key.
func FetchCredits(ctx context.Context, key, baseURL string) (Credits, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/credits", nil)
	if err != nil {
		return Credits{}, fmt.Errorf("cannot create credits request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return Credits{}, fmt.Errorf("cannot read credits: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return Credits{}, fmt.Errorf("cannot read credits response: %w", err)
	}
	if resp.StatusCode == http.StatusNotFound {
		return Credits{}, ErrCreditsUnsupported
	}
	if resp.StatusCode >= http.StatusBadRequest {
		var body struct {
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		message := ""
		if json.Unmarshal(data, &body) == nil && body.Error != nil {
			message = body.Error.Message
		}
		return Credits{}, &APIError{StatusCode: resp.StatusCode, Message: message}
	}
	var body struct {
		Data Credits `json:"data"`
	}
	if err := json.Unmarshal(data, &body); err != nil {
		return Credits{}, fmt.Errorf("cannot decode credits: %w", err)
	}
	return body.Data, nil
}

// ProviderStatus is the result of a startup provider check.
type ProviderStatus struct {
	TotalCredits   float64
	TotalUsage     float64
	Remaining      float64
	CheckedCredits bool
}

// CheckProvider fails fast when the account is out of credits or the embedding
// provider cannot be reached. It is called before an ingest or an eval so the
// run does not log one error per document or question.
func CheckProvider(ctx context.Context, key, baseURL string, embedder Embedder) (ProviderStatus, error) {
	var status ProviderStatus
	credits, err := FetchCredits(ctx, key, baseURL)
	switch {
	case err == nil:
		status.CheckedCredits = true
		status.TotalCredits = credits.TotalCredits
		status.TotalUsage = credits.TotalUsage
		status.Remaining = credits.TotalCredits - credits.TotalUsage
		if credits.TotalCredits > 0 && status.Remaining <= 0.01 {
			return status, fmt.Errorf("openrouter credits are exhausted (remaining %.2f)", status.Remaining)
		}
	case errors.Is(err, ErrCreditsUnsupported):
		// A proxy may not expose /credits. The embedding probe below decides.
	case IsKeyError(err):
		return status, err
	}
	if embedder == nil {
		return status, nil
	}
	probeCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if _, err := embedder.Embed(probeCtx, []string{"health check"}); err != nil {
		return status, fmt.Errorf("embedding provider check failed: %w", err)
	}
	return status, nil
}
