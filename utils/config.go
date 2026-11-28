package utils

import (
	"fmt"
	"strings"

	"github.com/spf13/viper"
)

type AppConfig struct {
	Port        int
	Environment string
	// DatabaseURL is the PostgreSQL connection string (env DATABASE_URL). Never log it.
	DatabaseURL string
	// SecretKey signs JWTs (HS256), EncryptionKey wraps them with AES-GCM. Shared by every service.
	SecretKey     string
	EncryptionKey string
	// InternalAPIKey is the shared secret for service-to-service calls (env INTERNAL_API_KEY).
	InternalAPIKey string
	// InternalAPIKeyRequired (env INTERNAL_API_KEY_REQUIRED, default true); false = log and allow.
	InternalAPIKeyRequired bool
	RabbitMQURL            string
	// Peer service base URLs.
	AiAPIURL      string
	AccountAPIURL string
	// StatisticsAPIURL is the admin credit tracker (empty = off).
	StatisticsAPIURL string
	// PaymentsAPIURL gives the plan quotas that open or close the app sections (empty = nothing closed).
	PaymentsAPIURL string
	// CollectorUserAgent identifies the collector to the careers sites it reads (robots.txt rules use its first word).
	CollectorUserAgent string
	// FrontendURL is where the app is served: the page of a book is the source link of its topics.
	FrontendURL string
	// Job boards (all optional): keys of the aggregators (a board without its key stays idle), and what boards search.
	AdzunaAppID, AdzunaAppKey string
	JSearchAPIKey             string
	TheirStackAPIKey          string
	CareerjetAPIKey           string
	BoardQueries              []string
	BoardCountries            []string
	TheirStackCountries       []string
}

// LoadConfig loads configuration from environment variables.
func LoadConfig() AppConfig {
	defer lockConfig()()
	viper.AutomaticEnv()
	return AppConfig{
		Port:                   getIntWithDefault("PORT", 8084),
		Environment:            getStringWithDefault("ENVIRONMENT", "development"),
		DatabaseURL:            getStringWithDefault("DATABASE_URL", "postgres://postgres:postgres@localhost:5432/jobs?sslmode=disable"),
		SecretKey:              getStringWithDefault("ITCHI_SECRET_KEY", ""),
		EncryptionKey:          getStringWithDefault("ITCHI_ENCRYPTION_KEY", ""),
		InternalAPIKey:         getStringWithDefault("INTERNAL_API_KEY", ""),
		InternalAPIKeyRequired: getBoolWithDefault("INTERNAL_API_KEY_REQUIRED", true),
		RabbitMQURL:            getStringWithDefault("RABBITMQ_URL", ""),
		AiAPIURL:               getStringWithDefault("AI_API_URL", "http://9itchi-ai-api:8083"),
		AccountAPIURL:          getStringWithDefault("ACCOUNT_API_URL", "http://9itchi-account-api:8081"),
		StatisticsAPIURL:       getStringWithDefault("STATISTICS_API_URL", "http://9itchi-statistics-api:8090"),
		PaymentsAPIURL:         getStringWithDefault("PAYMENTS_API_URL", "http://9itchi-payments-api:8089"),
		CollectorUserAgent:     getStringWithDefault("COLLECTOR_USER_AGENT", "9itchiBot/1.0 (+https://9itchi.tn/bot)"),
		FrontendURL:            getStringWithDefault("FRONTEND_URL", "http://localhost:3000"),
		AdzunaAppID:            getStringWithDefault("ADZUNA_APP_ID", ""),
		AdzunaAppKey:           getStringWithDefault("ADZUNA_APP_KEY", ""),
		JSearchAPIKey:          getStringWithDefault("JSEARCH_API_KEY", ""),
		TheirStackAPIKey:       getStringWithDefault("THEIRSTACK_API_KEY", ""),
		CareerjetAPIKey:        getStringWithDefault("CAREERJET_API_KEY", ""),
		BoardQueries:           getListWithDefault("BOARD_QUERIES", "stage,internship,PFE,stagiaire,alternance,ingénieur,engineer,développeur"),
		BoardCountries:         getListWithDefault("BOARD_COUNTRIES", "tn,fr"),
		TheirStackCountries:    getListWithDefault("THEIRSTACK_COUNTRIES", ""),
	}
}

// Validate fails fast on an unusable config. Only variable names are reported, never values.
func (c AppConfig) Validate() error {
	if c.Port < 1 {
		return fmt.Errorf("invalid PORT: must be a positive integer")
	}
	var bad []string
	if len(c.SecretKey) < 32 {
		bad = append(bad, "ITCHI_SECRET_KEY (min 32 chars)")
	}
	if len(c.EncryptionKey) < 32 {
		bad = append(bad, "ITCHI_ENCRYPTION_KEY (min 32 chars)")
	}
	if c.DatabaseURL == "" {
		bad = append(bad, "DATABASE_URL")
	}
	if c.InternalAPIKeyRequired && c.InternalAPIKey == "" {
		bad = append(bad, "INTERNAL_API_KEY")
	}
	if len(bad) > 0 {
		return fmt.Errorf("required environment variables are missing or invalid: %s", strings.Join(bad, ", "))
	}
	return nil
}

func getStringWithDefault(key, defaultValue string) string {
	viper.SetDefault(key, defaultValue)
	return viper.GetString(key)
}

func getIntWithDefault(key string, defaultValue int) int {
	viper.SetDefault(key, defaultValue)
	return viper.GetInt(key)
}

// getListWithDefault reads a comma-separated list, trimmed, without blanks.
func getListWithDefault(key, defaultValue string) []string {
	out := []string{}
	for _, v := range strings.Split(getStringWithDefault(key, defaultValue), ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func getBoolWithDefault(key string, defaultValue bool) bool {
	viper.SetDefault(key, defaultValue)
	return viper.GetBool(key)
}
