package config

import (
	"os"
	"strings"

	"github.com/charmbracelet/log"
)

// ConfigureLogging sends logs to stdout. Railway gets JSON so it can read the
// level field.
func ConfigureLogging() {
	log.SetOutput(os.Stdout)

	format := strings.ToLower(strings.TrimSpace(String("LOG_FORMAT")))
	if format == "" && onRailway() {
		format = "json"
	}

	switch format {
	case "json":
		log.SetFormatter(log.JSONFormatter)
	default:
		log.SetFormatter(log.TextFormatter)
	}
}

func onRailway() bool {
	return os.Getenv("RAILWAY_ENVIRONMENT") != "" ||
		os.Getenv("RAILWAY_ENVIRONMENT_ID") != "" ||
		os.Getenv("RAILWAY_PROJECT_ID") != ""
}
