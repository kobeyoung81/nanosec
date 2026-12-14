package main

import (
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/config"
	"github.com/kobeyoung81/nanosec/nanoagent/internal/tool"
)

// TestReadWindowBudget pins the read tool's budget (design D-7, A-18): a 64 KiB
// page is the floor, and a larger body budget raises the window with it. The
// previous 3/4-of-total derivation failed exactly here — 3/4 of 65 KiB is 48 KiB.
func TestReadWindowBudget(t *testing.T) {
	cases := []struct {
		chars int
		want  int
	}{
		{0, 64 << 10},
		{16000, 64 << 10},
		{64 << 10, 64 << 10},
		{128 << 10, 128 << 10},
	}
	for _, c := range cases {
		if got := readWindowBudget(c.chars); got != c.want {
			t.Errorf("readWindowBudget(%d) = %d, want %d", c.chars, got, c.want)
		}
	}
}

// TestReadToolBudgets pins the wiring the round-5 review found broken: the body
// cap is the agent's own budget, and the window is the 64 KiB floor. Passing the
// window as the body (or zeroing the cap) is what let a 16 000-byte agent get a
// 64 KiB page whose footer the loop cut off.
func TestReadToolBudgets(t *testing.T) {
	cases := []struct {
		chars       int
		wantWindow  int
		wantBodyCap int
	}{
		{0, 64 << 10, 0},
		{16000, 64 << 10, 16000},
		{64 << 10, 64 << 10, 64 << 10},
		{128 << 10, 128 << 10, 128 << 10},
	}
	for _, c := range cases {
		window, body := readToolBudgets(c.chars)
		if window != c.wantWindow || body != c.wantBodyCap {
			t.Errorf("readToolBudgets(%d) = (%d, %d), want (%d, %d)",
				c.chars, window, body, c.wantWindow, c.wantBodyCap)
		}
	}
}

// TestEffectiveShellTimeout pins the precedence the reviewer's N1 named as
// untested: a subagent profile beats the agent's own setting, which beats the
// platform default.
func TestEffectiveShellTimeout(t *testing.T) {
	const (
		profile = 45 * time.Second
		agent   = 120 * time.Second
		global  = 180 * time.Second
	)
	cases := []struct {
		name                   string
		profile, agent, global time.Duration
		want                   time.Duration
	}{
		{"profile wins", profile, agent, global, profile},
		{"agent setting when no profile", 0, agent, global, agent},
		{"global when nothing is set", 0, 0, global, global},
		{"zero everywhere", 0, 0, 0, 0},
	}
	for _, c := range cases {
		if got := effectiveShellTimeout(c.profile, c.agent, c.global); got != c.want {
			t.Errorf("%s: effectiveShellTimeout = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestToolDefaultsMatchConfig keeps the tool package's own default from drifting
// away from the configuration default (reviewer's N4: two constants, one value).
func TestToolDefaultsMatchConfig(t *testing.T) {
	newTool := tool.NewShellTool(tool.Runtime{})
	if got := newTool.Timeout; got != config.DefaultShellTimeout {
		t.Errorf("tool default timeout = %v, config default = %v", got, config.DefaultShellTimeout)
	}
}
