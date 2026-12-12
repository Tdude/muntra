package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	HTTPAddr     string
	RedisURL     string
	PostgresDSN  string
	AllowedSites map[string]bool
	// SiteOrigins maps site_id → set of allowed Origin/Referer hosts.
	// When set for a site, /collect rejects events from other hosts. When
	// empty for a site (or unset entirely), origin validation is skipped
	// for that site — backward-compatible default.
	SiteOrigins    map[string]map[string]bool
	FlushInterval  time.Duration
	FlushBatchSize int
	RollupInterval time.Duration
	DashboardToken string
	// IngestToken authenticates server-to-server reports on /collect/bot.
	// Defaults to DashboardToken when unset, so bot counting works the moment
	// the binary ships without a new secret having to be rolled out to every
	// tenant first. Set MUNTRA_INGEST_TOKEN to separate the two: the dashboard
	// token is read-only, this one writes.
	IngestToken string
	// GeoIPDB is the path to a country-level .mmdb file (DB-IP Lite or
	// MaxMind GeoLite2-Country). Missing file = country stays empty.
	GeoIPDB string
	// RetentionInterval is how often bot_events is aged out.
	RetentionInterval time.Duration
	// BotIPRetentionDays nulls bot_events.ip after this many days, keeping the
	// row and everything else on it. Storing bot addresses is a deliberate
	// exception to the no-raw-IP rule; expiring them keeps that exception
	// bounded in time as well as in scope.
	BotIPRetentionDays int
	// BotRetentionDays deletes bot_events rows after this many days.
	BotRetentionDays int
	// BotRetentionMaxDays is the ceiling both of the above are clamped to.
	//
	// It exists so a first-time operator cannot accidentally keep bot
	// addresses forever: "forever" is not a value this service will accept by
	// default, it has to be chosen deliberately by raising the roof. Set the
	// roof itself to 0 to remove the limit entirely, which is the one setting
	// that should require a conscious decision.
	BotRetentionMaxDays int
}

func Load() (*Config, error) {
	cfg := &Config{
		HTTPAddr:            getEnv("MUNTRA_HTTP_ADDR", ":8090"),
		RedisURL:            getEnv("MUNTRA_REDIS_URL", "redis://localhost:6379/0"),
		PostgresDSN:         os.Getenv("MUNTRA_POSTGRES_DSN"),
		AllowedSites:        parseList(getEnv("MUNTRA_ALLOWED_SITES", "")),
		FlushInterval:       parseDuration(getEnv("MUNTRA_FLUSH_INTERVAL", "60s"), 60*time.Second),
		FlushBatchSize:      parseInt(getEnv("MUNTRA_FLUSH_BATCH_SIZE", "500"), 500),
		RollupInterval:      parseDuration(getEnv("MUNTRA_ROLLUP_INTERVAL", "15m"), 15*time.Minute),
		DashboardToken:      os.Getenv("MUNTRA_DASHBOARD_TOKEN"),
		IngestToken:         os.Getenv("MUNTRA_INGEST_TOKEN"),
		SiteOrigins:         parseSiteOrigins(os.Getenv("MUNTRA_SITE_ORIGINS")),
		GeoIPDB:             getEnv("MUNTRA_GEOIP_DB", "/geo/country.mmdb"),
		RetentionInterval:   parseDuration(getEnv("MUNTRA_RETENTION_INTERVAL", "6h"), 6*time.Hour),
		BotIPRetentionDays:  parseIntAllowZero(getEnv("MUNTRA_BOT_IP_RETENTION_DAYS", "30"), 30),
		BotRetentionDays:    parseIntAllowZero(getEnv("MUNTRA_BOT_RETENTION_DAYS", "180"), 180),
		BotRetentionMaxDays: parseIntAllowZero(getEnv("MUNTRA_BOT_RETENTION_MAX_DAYS", "365"), 365),
	}
	cfg.applyRetentionRoof()
	if cfg.PostgresDSN == "" {
		return nil, fmt.Errorf("MUNTRA_POSTGRES_DSN required")
	}
	if len(cfg.AllowedSites) == 0 {
		return nil, fmt.Errorf("MUNTRA_ALLOWED_SITES required (comma-separated site ids)")
	}
	if cfg.DashboardToken == "" {
		return nil, fmt.Errorf("MUNTRA_DASHBOARD_TOKEN required (shared secret for /api/* endpoints)")
	}
	if cfg.IngestToken == "" {
		cfg.IngestToken = cfg.DashboardToken
	}
	return cfg, nil
}

// applyRetentionRoof clamps the bot retention settings and explains every
// adjustment it makes, because a silently-ignored setting is worse than a
// rejected one.
//
// Three rules:
//
//  1. 0 means "never expire", which exceeds any finite roof by definition, so
//     under a roof it becomes the roof rather than infinity. Genuinely
//     disabling expiry means setting the roof to 0 on purpose.
//  2. Anything above the roof is lowered to it.
//  3. Address scrubbing cannot outlive the row it is scrubbing: an
//     ip-retention longer than row-retention is a no-op that reads like a
//     setting, so it is clamped down to match.
func (c *Config) applyRetentionRoof() {
	roof := c.BotRetentionMaxDays

	if roof > 0 {
		if c.BotRetentionDays == 0 || c.BotRetentionDays > roof {
			if c.BotRetentionDays == 0 {
				slog.Warn("config: bot row retention was unlimited; clamped to the roof",
					"roof_days", roof,
					"hint", "set MUNTRA_BOT_RETENTION_MAX_DAYS=0 to allow keeping rows forever")
			} else {
				slog.Warn("config: bot row retention exceeds the roof; clamped",
					"requested_days", c.BotRetentionDays, "roof_days", roof)
			}
			c.BotRetentionDays = roof
		}
		if c.BotIPRetentionDays == 0 || c.BotIPRetentionDays > roof {
			if c.BotIPRetentionDays == 0 {
				slog.Warn("config: bot ip retention was unlimited; clamped to the roof",
					"roof_days", roof,
					"hint", "set MUNTRA_BOT_RETENTION_MAX_DAYS=0 to allow keeping addresses forever")
			} else {
				slog.Warn("config: bot ip retention exceeds the roof; clamped",
					"requested_days", c.BotIPRetentionDays, "roof_days", roof)
			}
			c.BotIPRetentionDays = roof
		}
	}

	// Scrubbing an address after its row is gone does nothing. Clamp rather
	// than error, but say so: the operator asked for something impossible.
	if c.BotRetentionDays > 0 && c.BotIPRetentionDays > c.BotRetentionDays {
		slog.Warn("config: bot ip retention outlives row retention; clamped to match",
			"ip_days", c.BotIPRetentionDays, "row_days", c.BotRetentionDays)
		c.BotIPRetentionDays = c.BotRetentionDays
	}
}

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func parseList(s string) map[string]bool {
	m := map[string]bool{}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			m[part] = true
		}
	}
	return m
}

func parseDuration(s string, def time.Duration) time.Duration {
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return def
	}
	return d
}

func parseInt(s string, def int) int {
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return def
	}
	return n
}

// parseIntAllowZero is parseInt for settings where 0 is a meaningful value
// rather than a mistake. Retention uses 0 to mean "never expire", which
// parseInt would silently turn back into the default.
func parseIntAllowZero(s string, def int) int {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return def
	}
	return n
}

// parseSiteOrigins reads MUNTRA_SITE_ORIGINS in the form:
//
//	site_id:host1,host2|site_id:host3|...
//
// e.g. "obojen:obojen.com,www.obojen.com|rebelkayaks:rebelkayaks.eu"
func parseSiteOrigins(s string) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	if s == "" {
		return out
	}
	for _, pair := range strings.Split(s, "|") {
		parts := strings.SplitN(pair, ":", 2)
		if len(parts) != 2 {
			continue
		}
		siteID := strings.TrimSpace(parts[0])
		hosts := map[string]bool{}
		for _, h := range strings.Split(parts[1], ",") {
			h = strings.TrimSpace(strings.ToLower(h))
			if h != "" {
				hosts[h] = true
			}
		}
		if siteID != "" && len(hosts) > 0 {
			out[siteID] = hosts
		}
	}
	return out
}
