// Package admincfg reads the workspace component of the platform configuration.
//
// The sweeper's windows (pending, tool_result, private-thread retention, scan
// interval, tool_result cap) are operational knobs: changing one must not need a
// redeploy. They live in nanoadmin's admin_config under the "workspace"
// component, and this client reads them with a short cache. An unreachable or
// malformed admin falls back to the shipped defaults, per key, so a config
// outage never stops the sweeper.
package admincfg

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Defaults are what a deployment without a seeded workspace component gets.
const (
	DefaultPendingTTL         = 15 * time.Minute
	DefaultToolResultTTL      = 7 * 24 * time.Hour
	DefaultPrivateThreadTTL   = 30 * 24 * time.Hour
	DefaultInterval           = time.Minute
	DefaultToolResultMaxBytes = 16 << 10
)

// ConvSweep is the conversation sweeper's configuration.
type ConvSweep struct {
	PendingTTL         time.Duration
	ToolResultTTL      time.Duration
	PrivateThreadTTL   time.Duration
	Interval           time.Duration
	ToolResultMaxBytes int
}

// DefaultConvSweep returns the shipped values.
func DefaultConvSweep() ConvSweep {
	return ConvSweep{
		PendingTTL:         DefaultPendingTTL,
		ToolResultTTL:      DefaultToolResultTTL,
		PrivateThreadTTL:   DefaultPrivateThreadTTL,
		Interval:           DefaultInterval,
		ToolResultMaxBytes: DefaultToolResultMaxBytes,
	}
}

// Source is what the sweeper needs: one configuration snapshot per pass.
type Source interface {
	ConvSweep(ctx context.Context) ConvSweep
}

// Client caches one component's items for cacheTTL.
type Client struct {
	adminURL string
	token    string
	http     *http.Client
	ttl      time.Duration
	now      func() time.Time

	mu     sync.Mutex
	value  ConvSweep
	readAt time.Time
	read   bool
}

// New builds a client for one admin URL and internal token.
func New(adminURL, token string) *Client {
	return &Client{
		adminURL: strings.TrimRight(adminURL, "/"),
		token:    token,
		http:     &http.Client{Timeout: 5 * time.Second},
		ttl:      time.Minute,
		now:      time.Now,
	}
}

// ConvSweep returns the current configuration, cached for one minute. A failed
// read keeps the last good snapshot; before the first success it returns the
// shipped defaults.
func (c *Client) ConvSweep(ctx context.Context) ConvSweep {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if c.read && now.Sub(c.readAt) < c.ttl {
		return c.value
	}
	value, err := c.fetch(ctx)
	if err == nil {
		c.value = value
	} else if !c.read {
		c.value = DefaultConvSweep()
	}
	c.readAt, c.read = now, true
	return c.value
}

func (c *Client) fetch(ctx context.Context) (ConvSweep, error) {
	if c.adminURL == "" {
		return DefaultConvSweep(), fmt.Errorf("admin url is not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.adminURL+"/api/v1/config/workspace", nil)
	if err != nil {
		return DefaultConvSweep(), err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return DefaultConvSweep(), err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return DefaultConvSweep(), fmt.Errorf("admin answered %d", resp.StatusCode)
	}
	var payload struct {
		Items []struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return DefaultConvSweep(), fmt.Errorf("decode config: %w", err)
	}
	values := make(map[string]string, len(payload.Items))
	for _, item := range payload.Items {
		values[item.Key] = item.Value
	}
	out := DefaultConvSweep()
	if minutes, ok := positiveInt(values, "conv.pendingMinutes"); ok {
		out.PendingTTL = time.Duration(minutes) * time.Minute
	}
	if days, ok := positiveInt(values, "conv.toolResultDays"); ok {
		out.ToolResultTTL = time.Duration(days) * 24 * time.Hour
	}
	if days, ok := positiveInt(values, "conv.privateThreadDays"); ok {
		out.PrivateThreadTTL = time.Duration(days) * 24 * time.Hour
	}
	if seconds, ok := positiveInt(values, "conv.sweepIntervalSeconds"); ok {
		out.Interval = time.Duration(seconds) * time.Second
	}
	if bytes, ok := positiveInt(values, "conv.toolResultMaxBytes"); ok {
		out.ToolResultMaxBytes = int(bytes)
	}
	return out, nil
}

func positiveInt(values map[string]string, key string) (int64, bool) {
	raw, ok := values[key]
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}
