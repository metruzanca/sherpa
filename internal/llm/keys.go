package llm

import (
	"context"
	"strings"
)

type apiKeyContextKey struct{}

// WithAPIKey attaches a per-request OpenRouter key to the context. The Discord
// path sets one key per guild. CLI paths leave it empty and use the client's
// configured key.
func WithAPIKey(ctx context.Context, key string) context.Context {
	return context.WithValue(ctx, apiKeyContextKey{}, strings.TrimSpace(key))
}

func resolveAPIKey(ctx context.Context, fallback string) string {
	if ctx != nil {
		if key, _ := ctx.Value(apiKeyContextKey{}).(string); key != "" {
			return key
		}
	}
	return strings.TrimSpace(fallback)
}
