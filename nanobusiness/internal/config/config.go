// Package config reads the business module's environment.
//
// Every value has a default that matches the plan's card, so a container with no
// environment still starts and answers /healthz. Parsing never fails: a value
// that cannot be understood falls back to the default and is reported by the
// server's startup log, which is better than refusing to boot a fresh module.
package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// Config is the whole of the module's runtime configuration.
type Config struct {
	Addr    string
	Enabled bool
	Tick    time.Duration
	Workers int
	// AckLease bounds the dispatch -> acknowledgement wait. Zero means the
	// default (5m); FromEnv never produces zero.
	AckLease time.Duration
	// AckLeaseFallback records that NANOSEC_BUSINESS_ACK_LEASE was set but
	// unusable, so serve can say so once at startup.
	AckLeaseFallback bool
	// WorkLease bounds "acknowledged but silent". Zero means the default (15m);
	// FromEnv never produces zero.
	WorkLease time.Duration
	// WorkLeaseFallback records an unusable NANOSEC_BUSINESS_WORK_LEASE.
	WorkLeaseFallback bool
	// PublicURL is the base address the agent runtime uses to report turn
	// state back (NANOSEC_BUSINESS_URL). No path, no /mcp suffix.
	PublicURL       string
	MaxSpecBytes    int64
	StreamTicketTTL time.Duration
	SSEKeepalive    time.Duration
	MongoURI        string
	BusURL          string
	PortalURL       string
	AdminURL        string
	InternalToken   string
	// UIDir is the built front end this module contributes to the portal
	// (served at /plugins/business/). Empty disables it: the API still works.
	UIDir string
}

// Defaults returns the values the plan pins: 1s tick, 8 workers, 5m receipt
// window, 15m silence window, 4MB spec, 30s stream ticket, 15s keepalive.
func Defaults() Config {
	return Config{
		Addr:            ":8080",
		Enabled:         true,
		Tick:            time.Second,
		Workers:         8,
		AckLease:        5 * time.Minute,
		WorkLease:       15 * time.Minute,
		MaxSpecBytes:    4 << 20,
		StreamTicketTTL: 30 * time.Second,
		SSEKeepalive:    15 * time.Second,
		PublicURL:       "http://nanobusiness:8080",
		UIDir:           "/app/web",
	}
}

// FromEnv overlays environment variables on the defaults. get is os.Getenv in
// production and a map lookup in tests.
func FromEnv(get func(string) string) Config {
	c := Defaults()
	if v := get("NANOSEC_BUSINESS_ADDR"); v != "" {
		c.Addr = v
	}
	if v := get("NANOSEC_BUSINESS_ENABLED"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			c.Enabled = b
		}
	}
	c.Tick = duration(get, "NANOSEC_BUSINESS_TICK", c.Tick)
	c.AckLease, c.AckLeaseFallback = durationReport(get, "NANOSEC_BUSINESS_ACK_LEASE", c.AckLease)
	c.WorkLease, c.WorkLeaseFallback = durationReport(get, "NANOSEC_BUSINESS_WORK_LEASE", c.WorkLease)
	c.StreamTicketTTL = duration(get, "NANOSEC_BUSINESS_STREAM_TICKET_TTL", c.StreamTicketTTL)
	c.SSEKeepalive = duration(get, "NANOSEC_BUSINESS_SSE_KEEPALIVE", c.SSEKeepalive)
	if v := get("NANOSEC_BUSINESS_WORKERS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			c.Workers = n
		}
	}
	if v := get("NANOSEC_BUSINESS_MAX_SPEC"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			c.MaxSpecBytes = n
		}
	}
	c.MongoURI = get("NANOSEC_BUSINESS_MONGO_URI")
	c.BusURL = get("NANOSEC_BUS_URL")
	c.PortalURL = get("NANOSEC_PORTAL_URL")
	c.AdminURL = get("NANOSEC_ADMIN_URL")
	c.InternalToken = get("NANOSEC_BUS_INTERNAL_TOKEN")
	if v := get("NANOSEC_BUSINESS_URL"); v != "" {
		c.PublicURL = strings.TrimRight(v, "/")
	}
	if v := get("NANOSEC_BUSINESS_UI_DIR"); v != "" {
		c.UIDir = v
	}
	return c
}

// Load is FromEnv wired to the process environment.
func Load() Config { return FromEnv(os.Getenv) }

// durationReport is duration plus "did it fall back": a key the operator set
// and we had to ignore deserves a line at startup, the rest stay silent.
func durationReport(get func(string) string, key string, def time.Duration) (time.Duration, bool) {
	v := get(key)
	if v == "" {
		return def, false
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return def, true
	}
	return d, false
}

func duration(get func(string) string, key string, def time.Duration) time.Duration {
	v := get(key)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return def
	}
	return d
}
