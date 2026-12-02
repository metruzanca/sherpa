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

	switch strings.ToLower(strings.TrimSpace(String("LOG_LEVEL"))) {
	case "debug":
		log.SetLevel(log.DebugLevel)
	case "warn", "warning":
		log.SetLevel(log.WarnLevel)
	case "error":
		log.SetLevel(log.ErrorLevel)
	default:
		log.SetLevel(log.InfoLevel)
	}
}

func onRailway() bool {
	return os.Getenv("RAILWAY_ENVIRONMENT") != "" ||
		os.Getenv("RAILWAY_ENVIRONMENT_ID") != "" ||
		os.Getenv("RAILWAY_PROJECT_ID") != ""
}
