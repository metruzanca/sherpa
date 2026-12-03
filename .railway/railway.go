package main

import "github.com/railwayapp/railway-go-sdk"

// This repository manages only its own resources in the environment. Other
// repositories export their own partial name.
// See https://docs.railway.com/infrastructure-as-code#multi-repo-projects
const Partial = "sherpa"

func Railway(ctx railway.Context) railway.Project {
	ctx = railway.NewContext(ctx)
	data := railway.Volume("sherpa-volume", map[string]any{"sizeMB": 5000, "region": "us-east4-eqdc4a"})
	sherpa := railway.ServiceNamed("sherpa", railway.ServiceConfig{
		"build":              map[string]any{"buildEnvironment": "V3", "builder": "DOCKERFILE", "dockerfilePath": "Dockerfile"},
		"healthcheck":        "/healthz",
		"healthcheckTimeout": 30,
		"deploy": map[string]any{
			"ipv6EgressEnabled": true,
		},
		"restartPolicyType":       "ON_FAILURE",
		"restartPolicyMaxRetries": 5,
		"replicas":                map[string]any{"us-east4-eqdc4a": 1},
		"volumeMounts":            map[string]any{"/data": data},
		"env": map[string]any{
			"ADMIN_PASSWORD":              railway.Preserve(),
			"ADMIN_USERNAME":              railway.Preserve(),
			"BACKUP_DIR":                  railway.Preserve(),
			"BOT_NAME":                    railway.Preserve(),
			"CHAT_BUILD_MAX_TOKENS":       "1200",
			"CHAT_CONTEXT_MESSAGES":       "6",
			"CHAT_MAX_TOKENS":             "600",
			"CHAT_QUEUE_WAIT_SECONDS":     "15",
			"DB_PATH":                     railway.Preserve(),
			"EMBEDDING_DIMENSIONS":        railway.Preserve(),
			"EMBEDDING_MODEL":             railway.Preserve(),
			"GAME_PROFILE":                railway.Preserve(),
			"HEALTH_ADDR":                 railway.Preserve(),
			"INGEST_ON_START":             "true",
			"ITEMS_BASE_URL":              "https://cdn.jsdelivr.net/npm/@wfcd/items",
			"ITEMS_REGISTRY_URL":          "https://registry.npmjs.org/@wfcd/items/latest",
			"ITEMS_SYNC_ENABLED":          "true",
			"ITEMS_SYNC_TIMEOUT_SECONDS":  "20",
			"OPENROUTER_API_KEY":          railway.Preserve(),
			"OPENROUTER_MODEL":            railway.Preserve(),
			"OPENROUTER_REASONING_EFFORT": "low",
			"POINTED_FACT_LIMIT":          "4",
			"PORT":                        railway.Preserve(),
			"PRICE_FORCE_IPV6":            "true",
			"RETRIEVAL_VECTOR":            "true",
			"TOKEN":                       railway.Preserve(),
		},
	})
	return railway.ProjectNamed("sherpa", []any{sherpa})
}
