package config

import (
	"testing"
	"time"
)

func TestDefaultsMatchTheCard(t *testing.T) {
	c := Defaults()
	if c.Addr != ":8080" || !c.Enabled || c.Tick != time.Second || c.Workers != 8 {
		t.Fatalf("defaults drifted: %+v", c)
	}
	if c.Lease != 30*time.Minute || c.MaxSpecBytes != 4<<20 {
		t.Fatalf("lease/spec defaults drifted: %+v", c)
	}
	if c.StreamTicketTTL != 30*time.Second || c.SSEKeepalive != 15*time.Second {
		t.Fatalf("sse defaults drifted: %+v", c)
	}
}

func TestFromEnvOverrides(t *testing.T) {
	env := map[string]string{
		"NANOSEC_BUSINESS_ADDR":              ":9999",
		"NANOSEC_BUSINESS_ENABLED":           "false",
		"NANOSEC_BUSINESS_TICK":              "2s",
		"NANOSEC_BUSINESS_WORKERS":           "3",
		"NANOSEC_BUSINESS_LEASE":             "10m",
		"NANOSEC_BUSINESS_MAX_SPEC":          "1024",
		"NANOSEC_BUSINESS_MONGO_URI":         "mongodb://x",
		"NANOSEC_BUSINESS_STREAM_TICKET_TTL": "5s",
	}
	c := FromEnv(func(k string) string { return env[k] })
	if c.Addr != ":9999" || c.Enabled || c.Tick != 2*time.Second || c.Workers != 3 {
		t.Fatalf("overrides ignored: %+v", c)
	}
	if c.Lease != 10*time.Minute || c.MaxSpecBytes != 1024 || c.StreamTicketTTL != 5*time.Second {
		t.Fatalf("numeric overrides ignored: %+v", c)
	}
	if c.MongoURI != "mongodb://x" {
		t.Fatalf("mongo uri: %q", c.MongoURI)
	}
}

func TestFromEnvFallsBackOnGarbage(t *testing.T) {
	c := FromEnv(func(k string) string {
		switch k {
		case "NANOSEC_BUSINESS_TICK":
			return "not-a-duration"
		case "NANOSEC_BUSINESS_WORKERS":
			return "0"
		case "NANOSEC_BUSINESS_MAX_SPEC":
			return "-5"
		}
		return ""
	})
	d := Defaults()
	if c.Tick != d.Tick || c.Workers != d.Workers || c.MaxSpecBytes != d.MaxSpecBytes {
		t.Fatalf("garbage should keep defaults, got %+v", c)
	}
}
