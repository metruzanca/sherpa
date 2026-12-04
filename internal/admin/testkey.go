package admin

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
)

func probeOpenRouterKey(ctx context.Context, baseURL, apiKey string) (int, error) {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return 0, fmt.Errorf("empty key")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/key", nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("User-Agent", "sherpa-admin")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, nil
}
