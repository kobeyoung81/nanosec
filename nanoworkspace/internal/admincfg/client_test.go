package admincfg

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func adminServer(t *testing.T, items map[string]string) (*httptest.Server, *int32) {
	t.Helper()
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/config/workspace" {
			http.NotFound(w, r)
			return
		}
		atomic.AddInt32(&calls, 1)
		type item struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		}
		out := make([]item, 0, len(items))
		for k, v := range items {
			out = append(out, item{Key: k, Value: v})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"items": out})
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func TestConvSweepReadsTheWorkspaceComponent(t *testing.T) {
	srv, _ := adminServer(t, map[string]string{
		"conv.pendingMinutes":       "30",
		"conv.toolResultDays":       "3",
		"conv.privateThreadDays":    "60",
		"conv.sweepIntervalSeconds": "120",
		"conv.toolResultMaxBytes":   "4096",
	})
	client := New(srv.URL, "token")
	got := client.ConvSweep(context.Background())
	want := ConvSweep{
		PendingTTL:         30 * time.Minute,
		ToolResultTTL:      3 * 24 * time.Hour,
		PrivateThreadTTL:   60 * 24 * time.Hour,
		Interval:           120 * time.Second,
		ToolResultMaxBytes: 4096,
	}
	if got != want {
		t.Fatalf("config = %+v, want %+v", got, want)
	}
}

func TestConvSweepFallsBackPerKey(t *testing.T) {
	srv, _ := adminServer(t, map[string]string{
		"conv.pendingMinutes": "not a number",
		"conv.toolResultDays": "0",
	})
	client := New(srv.URL, "token")
	got := client.ConvSweep(context.Background())
	if got.PendingTTL != DefaultPendingTTL || got.ToolResultTTL != DefaultToolResultTTL {
		t.Fatalf("invalid values were accepted: %+v", got)
	}
}

func TestConvSweepKeepsTheLastGoodValue(t *testing.T) {
	srv, calls := adminServer(t, map[string]string{"conv.pendingMinutes": "5"})
	client := New(srv.URL, "token")
	client.ttl = 0
	client.now = func() time.Time { return time.Unix(1000, 0) }
	if got := client.ConvSweep(context.Background()); got.PendingTTL != 5*time.Minute {
		t.Fatalf("first read = %v", got.PendingTTL)
	}
	srv.Close()
	if got := client.ConvSweep(context.Background()); got.PendingTTL != 5*time.Minute {
		t.Fatalf("after a failed read = %v, want the last good value", got.PendingTTL)
	}
	if atomic.LoadInt32(calls) != 1 {
		t.Fatalf("admin calls = %d, want 1", atomic.LoadInt32(calls))
	}
}

func TestConvSweepCaches(t *testing.T) {
	srv, calls := adminServer(t, map[string]string{"conv.pendingMinutes": "5"})
	client := New(srv.URL, "token")
	client.now = func() time.Time { return time.Unix(1000, 0) }
	for i := 0; i < 5; i++ {
		client.ConvSweep(context.Background())
	}
	if atomic.LoadInt32(calls) != 1 {
		t.Fatalf("admin calls = %d, want 1 (one-minute cache)", atomic.LoadInt32(calls))
	}
}
