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
			"BACKUP_DIR":                  railway.Preserve(),
			"BOT_NAME":                    railway.Preserve(),
			"CHAT_BUILD_MAX_TOKENS":       "800",
			"CHAT_CONTEXT_MESSAGES":       "6",
			"CHAT_MAX_TOKENS":             "300",
			"DB_PATH":                     railway.Preserve(),
			"EMBEDDING_DIMENSIONS":        railway.Preserve(),
			"EMBEDDING_MODEL":             railway.Preserve(),
			"GAME_PROFILE":                railway.Preserve(),
			"HEALTH_ADDR":                 railway.Preserve(),
			"OPENROUTER_API_KEY":          railway.Preserve(),
			"OPENROUTER_MODEL":            railway.Preserve(),
			"OPENROUTER_REASONING_EFFORT": railway.Preserve(),
			"POINTED_FACT_LIMIT":          "3",
			"PORT":                        railway.Preserve(),
			"PRICE_FORCE_IPV6":            "true",
			"RETRIEVAL_VECTOR":            "true",
			"TOKEN":                       railway.Preserve(),
		},
	})
	return railway.ProjectNamed("sherpa", []any{sherpa})
}
