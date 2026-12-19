package config

import (
	"reflect"
	"testing"
	"time"
)

func TestDefaultsMatchTheCard(t *testing.T) {
	c := Defaults()
	if c.Addr != ":8080" || !c.Enabled || c.Tick != time.Second || c.Workers != 8 {
		t.Fatalf("defaults drifted: %+v", c)
	}
	if c.AckLease != 5*time.Minute || c.AckLeaseFallback || c.MaxSpecBytes != 4<<20 {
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
		"NANOSEC_BUSINESS_ACK_LEASE":         "10m",
		"NANOSEC_BUSINESS_MAX_SPEC":          "1024",
		"NANOSEC_BUSINESS_MONGO_URI":         "mongodb://x",
		"NANOSEC_BUSINESS_STREAM_TICKET_TTL": "5s",
	}
	c := FromEnv(func(k string) string { return env[k] })
	if c.Addr != ":9999" || c.Enabled || c.Tick != 2*time.Second || c.Workers != 3 {
		t.Fatalf("overrides ignored: %+v", c)
	}
	if c.AckLease != 10*time.Minute || c.MaxSpecBytes != 1024 || c.StreamTicketTTL != 5*time.Second {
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

// ackLease is the receipt window; "unusable" means fall back, loudly, and never
// wait five microseconds because someone wrote 0.
func TestConfigAckLease(t *testing.T) {
	cases := []struct {
		name     string
		value    string
		want     time.Duration
		fallback bool
	}{
		{"unset", "", 5 * time.Minute, false},
		{"five seconds", "5s", 5 * time.Second, false},
		{"unparsable", "abc", 5 * time.Minute, true},
		{"zero", "0", 5 * time.Minute, true},
		{"negative", "-1s", 5 * time.Minute, true},
	}
	for _, c := range cases {
		cfg := FromEnv(func(k string) string {
			if k == "NANOSEC_BUSINESS_ACK_LEASE" {
				return c.value
			}
			return ""
		})
		if cfg.AckLease != c.want || cfg.AckLeaseFallback != c.fallback {
			t.Fatalf("%s: ack_lease=%v fallback=%v, want %v/%v",
				c.name, cfg.AckLease, cfg.AckLeaseFallback, c.want, c.fallback)
		}
	}
}

// NANOSEC_BUSINESS_LEASE never reached a lease: the field it wrote was read by
// nobody. It is gone, and a test that compiles proves it.
func TestNoDeadLeaseKey(t *testing.T) {
	if _, ok := reflect.TypeOf(Config{}).FieldByName("Lease"); ok {
		t.Fatal("Config still carries the dead Lease field")
	}
	cfg := FromEnv(func(k string) string {
		if k == "NANOSEC_BUSINESS_LEASE" {
			return "10m"
		}
		return ""
	})
	if cfg.AckLease != 5*time.Minute {
		t.Fatalf("NANOSEC_BUSINESS_LEASE changed the receipt window: %v", cfg.AckLease)
	}
}

// L1: the silence window is configurable, defaults to 15m, and an unusable
// value falls back and says so.
func TestConfigWorkLease(t *testing.T) {
	if got := Defaults().WorkLease; got != 15*time.Minute {
		t.Fatalf("default work lease = %v, want 15m", got)
	}
	cases := []struct {
		name     string
		env      map[string]string
		want     time.Duration
		fallback bool
	}{
		{"unset", nil, 15 * time.Minute, false},
		{"5s", map[string]string{"NANOSEC_BUSINESS_WORK_LEASE": "5s"}, 5 * time.Second, false},
		{"garbage", map[string]string{"NANOSEC_BUSINESS_WORK_LEASE": "soon"}, 15 * time.Minute, true},
		{"negative", map[string]string{"NANOSEC_BUSINESS_WORK_LEASE": "-1h"}, 15 * time.Minute, true},
	}
	for _, c := range cases {
		cfg := FromEnv(func(k string) string { return c.env[k] })
		if cfg.WorkLease != c.want || cfg.WorkLeaseFallback != c.fallback {
			t.Fatalf("%s: got %v/%v, want %v/%v", c.name, cfg.WorkLease, cfg.WorkLeaseFallback, c.want, c.fallback)
		}
	}
}

// L13: the business unit publishes its own base URL for turn reports.
func TestConfigPublicURL(t *testing.T) {
	if got := Defaults().PublicURL; got != "http://nanobusiness:8080" {
		t.Fatalf("default public url = %q", got)
	}
	cfg := FromEnv(func(k string) string {
		if k == "NANOSEC_BUSINESS_URL" {
			return "http://bu.internal:9000/"
		}
		return ""
	})
	if cfg.PublicURL != "http://bu.internal:9000" {
		t.Fatalf("public url = %q, want the trailing slash trimmed", cfg.PublicURL)
	}
}
