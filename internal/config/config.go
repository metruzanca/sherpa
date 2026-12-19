// Package config loads environment configuration and the game profile.
package config

import (
	"strings"

	"github.com/joho/godotenv"
	"github.com/spf13/viper"
)

// Load reads .env, registers defaults, and enables environment lookups.
func Load() {
	setDefaults()
	_ = godotenv.Load()
	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_", "-", "_"))
	viper.AutomaticEnv()
}

func setDefaults() {
	viper.SetDefault("BOT_NAME", "Sherpa")
	viper.SetDefault("COMMUNITY_NAME", "")
	viper.SetDefault("LOG_FORMAT", "")
	viper.SetDefault("LOG_LEVEL", "info")
	viper.SetDefault("STARTUP_MESSAGE", true)
	viper.SetDefault("BETA_MODE", true)
	viper.SetDefault("BETA_DISCLAIMER", "")

	viper.SetDefault("OPENROUTER_BASE_URL", "https://openrouter.ai/api/v1")
	viper.SetDefault("OPENROUTER_MODEL", "deepseek/deepseek-v4.1-flash-1017")
	viper.SetDefault("OPENROUTER_REASONING_EFFORT", "")
	viper.SetDefault("OPENROUTER_APP_URL", "https://github.com/metruzanca/sherpa")
	viper.SetDefault("EMBEDDING_MODEL", "openai/text-embedding-3-small")
	viper.SetDefault("EMBEDDING_DIMENSIONS", 1536)
	viper.SetDefault("EMBEDDING_TIMEOUT_SECONDS", 3)

	viper.SetDefault("DB_PATH", "./data/sherpa.db")
	viper.SetDefault("GAME_PROFILE", "./config/warframe.yaml")
	viper.SetDefault("EXEMPLAR_DIR", "./curated/exemplars/warframe")
	viper.SetDefault("HEALTH_ADDR", ":8080")
	viper.SetDefault("DISCORD_GUILD_ID", "")

	viper.SetDefault("ACCESS_CONTACT", "metruzanca")
	viper.SetDefault("ACCESS_DENIAL_COOLDOWN_SECONDS", 60)

	viper.SetDefault("ADMIN_USERNAME", "")
	viper.SetDefault("ADMIN_PASSWORD", "")
	viper.SetDefault("ADMIN_SESSION_HOURS", 12)

	viper.SetDefault("CHAT_CONTEXT_MESSAGES", 6)
	viper.SetDefault("CHAT_MAX_TOKENS", 4000)
	viper.SetDefault("CHAT_BUILD_MAX_TOKENS", 8000)
	viper.SetDefault("CHAT_MAX_CONTEXT_CHARS", 16000)
	viper.SetDefault("CHAT_MAX_ROUNDS", 4)
	viper.SetDefault("CHAT_MAX_TOOL_CHARS", 24000)
	viper.SetDefault("CHAT_TIMEOUT_SECONDS", 75)
	viper.SetDefault("CHAT_MAX_CONCURRENT", 4)
	viper.SetDefault("CHAT_RATE_LIMIT_SECONDS", 10)
	viper.SetDefault("CHAT_QUEUE_WAIT_SECONDS", 15)
	viper.SetDefault("VISION_ENABLED", true)
	viper.SetDefault("VISION_MAX_IMAGES", 4)
	viper.SetDefault("VISION_MAX_IMAGE_MB", 8)
	viper.SetDefault("VISION_DETAIL", "auto")

	viper.SetDefault("RATINGS_ENABLED", true)

	viper.SetDefault("MEMORY_ENABLED", true)
	viper.SetDefault("MEMORY_MAX_FACTS", 8)
	viper.SetDefault("MEMORY_MAX_FACT_CHARS", 200)
	viper.SetDefault("MEMORY_MAX_CHARS", 1000)
	viper.SetDefault("MEMORY_TURN_MESSAGES", 6)
	viper.SetDefault("MEMORY_TURN_CHARS", 1500)
	viper.SetDefault("MEMORY_TURN_MESSAGE_CHARS", 800)

	viper.SetDefault("RETRIEVAL_CANDIDATES", 20)
	viper.SetDefault("RETRIEVAL_PER_DOCUMENT", 2)
	viper.SetDefault("RETRIEVAL_VECTOR", true)
	viper.SetDefault("FACT_LIMIT", 6)
	viper.SetDefault("GUIDANCE_LIMIT", 2)
	viper.SetDefault("GUIDANCE_MIN_SCORE", 0.020)
	viper.SetDefault("GUIDANCE_MAX_CHARS", 5000)
	viper.SetDefault("PRICE_ENABLED", true)
	viper.SetDefault("PRICE_CACHE_SECONDS", 60)
	viper.SetDefault("PRICE_PROXY_URL", "")
	viper.SetDefault("PRICE_FORCE_IPV6", false)

	viper.SetDefault("ITEMS_SYNC_ENABLED", true)
	viper.SetDefault("ITEMS_SYNC_TIMEOUT_SECONDS", 20)
	viper.SetDefault("ITEMS_REGISTRY_URL", "https://registry.npmjs.org/@wfcd/items/latest")
	viper.SetDefault("ITEMS_BASE_URL", "https://cdn.jsdelivr.net/npm/@wfcd/items")

	viper.SetDefault("INGEST_LIMIT", 0)
	viper.SetDefault("INGEST_MAX_CHARS", 2200)
	viper.SetDefault("INGEST_ON_START", false)
	// A daily pass is the default so an idle deployment does not hammer the
	// wiki. Lower the busy interval from the admin page during a release.
	viper.SetDefault("INGEST_REFRESH_HOURS", 24)
	viper.SetDefault("INGEST_CHANGES_ENABLED", true)
	viper.SetDefault("INGEST_CHANGES_BUSY_MINUTES", 1440)
	viper.SetDefault("INGEST_CHANGES_QUIET_MINUTES", 1440)
	viper.SetDefault("INGEST_CHANGES_BUSY_PAGES", 5)
	viper.SetDefault("INGEST_CHANGES_QUIET_CYCLES", 3)
	viper.SetDefault("INGEST_CHANGES_MAX", 100)
	viper.SetDefault("INGEST_CHANGES_MIN_BYTES", 500)
	viper.SetDefault("INGEST_CHANGES_LOOKBACK_DAYS", 7)

	viper.SetDefault("BACKUP_DIR", "./data/backups")
	viper.SetDefault("BACKUP_KEEP", 3)
}

// String returns a trimmed environment string.
func String(key string) string {
	return strings.TrimSpace(viper.GetString(key))
}

// Int returns an environment integer.
func Int(key string) int {
	return viper.GetInt(key)
}

// Float64 returns an environment float.
func Float64(key string) float64 {
	return viper.GetFloat64(key)
}

// Bool returns an environment boolean.
func Bool(key string) bool {
	return viper.GetBool(key)
}

// BotName is the name the bot uses for itself.
func BotName() string {
	name := String("BOT_NAME")
	if name == "" {
		return "Sherpa"
	}
	return name
}

// AppURL is sent to OpenRouter for attribution.
func AppURL() string {
	return String("OPENROUTER_APP_URL")
}
