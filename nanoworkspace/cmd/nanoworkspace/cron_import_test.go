package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/agents"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/cron"
)

func legacyFile(t *testing.T, jobs ...legacyCronJob) string {
	t.Helper()
	raw, err := json.Marshal(legacyCronFile{Version: 1, Jobs: jobs})
	if err != nil {
		t.Fatalf("marshal legacy file: %v", err)
	}
	return string(raw)
}

func pageLister(pages [][]agents.CronAgentRef) func(context.Context, string, int) ([]agents.CronAgentRef, string, error) {
	index := map[string]int{"": 0}
	for i := 0; i < len(pages)-1; i++ {
		if len(pages[i]) == 0 {
			continue
		}
		index[pages[i][len(pages[i])-1].ID] = i + 1
	}
	return func(_ context.Context, cursor string, _ int) ([]agents.CronAgentRef, string, error) {
		at, ok := index[cursor]
		if !ok {
			return nil, "", nil
		}
		next := ""
		if at+1 < len(pages) {
			next = pages[at][len(pages[at])-1].ID
		}
		return pages[at], next, nil
	}
}

func threeJobs() []legacyCronJob {
	every := int64(60000)
	next := int64(1_795_000_000_000)
	last := next - 60000
	at := int64(1_796_000_000_000)
	return []legacyCronJob{
		{
			ID: "job-1", Name: "every job", Enabled: true,
			Schedule:    mkLegacySchedule(&every, nil, ""),
			Payload:     mkLegacyPayload("run every", "web", "task-old-1", "plan"),
			State:       mkLegacyState(&next, &last, "ok", ""),
			CreatedAtMS: 1_700_000_000_000, UpdatedAtMS: 1_700_000_001_000,
		},
		{
			ID: "job-2", Name: "disabled cron", Enabled: false,
			Schedule:    mkLegacySchedule(nil, nil, "0 9 * * *"),
			Payload:     mkLegacyPayload("run cron", "web", "task-old-2", ""),
			State:       mkLegacyState(nil, nil, "", ""),
			CreatedAtMS: 1_700_000_000_000, UpdatedAtMS: 1_700_000_002_000,
		},
		{
			ID: "job-3", Name: "one shot", Enabled: true,
			Schedule:    mkLegacySchedule(nil, &at, ""),
			Payload:     mkLegacyPayload("run once", "cli", "task-old-3", "build"),
			State:       mkLegacyState(&at, nil, "", ""),
			CreatedAtMS: 0, UpdatedAtMS: 0,
		},
	}
}

func mkLegacySchedule(every, at *int64, expr string) legacyCronSchedule {
	var s legacyCronSchedule
	switch {
	case every != nil:
		s.Kind, s.EveryMS = "every", every
	case at != nil:
		s.Kind, s.AtMS = "at", at
	default:
		s.Kind, s.Expr = "cron", expr
	}
	return s
}

func mkLegacyPayload(message, channel, chatID, mode string) legacyCronPayload {
	return legacyCronPayload{Message: message, Channel: channel, ChatID: chatID, Mode: mode}
}

func mkLegacyState(next, last *int64, status, lastErr string) legacyCronState {
	return legacyCronState{NextRunAtMS: next, LastRunAtMS: last, LastStatus: status, LastError: lastErr}
}

func TestCronImportMigratesAllAgentsAcrossPages(t *testing.T) {
	ctx := context.Background()
	repo := cron.NewMemoryRepo()
	files := map[string]string{
		"agent-a": legacyFile(t, threeJobs()...),
		"agent-b": "", // no file
	}
	pages := [][]agents.CronAgentRef{
		{{ID: "agent-a", UserID: "u1"}},
		{{ID: "agent-b", UserID: "u2"}},
	}
	fixed := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	var out bytes.Buffer
	deps := cronImportDeps{
		listAgents: pageLister(pages),
		readFile: func(_ context.Context, agentID, userID, path string) (string, bool, error) {
			if agentID == "agent-b" {
				return "", false, nil
			}
			raw, ok := files[agentID]
			return raw, ok, nil
		},
		repo: repo,
		now:  func() time.Time { return fixed },
		out:  &out,
	}
	dir := t.TempDir()
	res, err := runCronImport(ctx, deps, cronImportOptions{BackupDir: dir, Limit: 1})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if res.AgentsScanned != 2 || res.JobsImported != 3 || res.JobsSkipped != 0 {
		t.Fatalf("result = %+v, want scanned 2 imported 3 skipped 0", res)
	}
	if res.BackupFile == "" {
		t.Fatal("no backup report written")
	}
	raw, err := os.ReadFile(res.BackupFile)
	if err != nil {
		t.Fatalf("read backup: %v", err)
	}
	var report cronImportReport
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatalf("decode backup: %v", err)
	}
	if report.Counts.JobsImported != 3 || len(report.Agents) != 2 {
		t.Fatalf("report = %+v", report.Counts)
	}

	tasks, err := repo.List(ctx, "u1")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(tasks) != 3 {
		t.Fatalf("imported %d tasks, want 3", len(tasks))
	}
	byName := map[string]*cron.Task{}
	for _, task := range tasks {
		byName[task.Name] = task
	}
	every := byName["every job"]
	if every == nil {
		t.Fatal("every job missing")
	}
	if every.AgentID != "agent-a" || every.Channel != "web" || every.ChatID != "task-old-1" ||
		every.Mode != "plan" || !every.Enabled || every.Message != "run every" {
		t.Fatalf("every job = %+v", every)
	}
	if every.Schedule.Kind != "every" || every.Schedule.EveryMS == nil || *every.Schedule.EveryMS != 60000 {
		t.Fatalf("every schedule = %+v", every.Schedule)
	}
	if every.State.NextRunAtMS == nil || every.State.LastRunAtMS == nil || every.State.LastStatus != "ok" {
		t.Fatalf("every state = %+v", every.State)
	}
	if !every.CreatedAt.Equal(time.UnixMilli(1_700_000_000_000).UTC()) ||
		!every.UpdatedAt.Equal(time.UnixMilli(1_700_000_001_000).UTC()) {
		t.Fatalf("every timestamps = %v / %v", every.CreatedAt, every.UpdatedAt)
	}
	if !strings.HasPrefix(every.ID, "cron-mig-") || len(every.ID) != len("cron-mig-")+8 {
		t.Fatalf("every id = %q", every.ID)
	}
	cronTask := byName["disabled cron"]
	if cronTask == nil || cronTask.Enabled || cronTask.Schedule.Kind != "cron" || cronTask.Schedule.Expr != "0 9 * * *" {
		t.Fatalf("cron task = %+v", cronTask)
	}
	atTask := byName["one shot"]
	if atTask == nil || atTask.Schedule.Kind != "at" || atTask.Schedule.AtMS == nil ||
		*atTask.Schedule.AtMS != 1_796_000_000_000 || atTask.Channel != "cli" || atTask.Mode != "build" {
		t.Fatalf("at task = %+v", atTask)
	}
	if !atTask.CreatedAt.Equal(fixed) || !atTask.UpdatedAt.Equal(fixed) {
		t.Fatalf("zero timestamps should use the import time: %v / %v", atTask.CreatedAt, atTask.UpdatedAt)
	}

	// Second run is idempotent: all skipped, no duplicates.
	res2, err := runCronImport(ctx, deps, cronImportOptions{BackupDir: dir, Limit: 1})
	if err != nil {
		t.Fatalf("second import: %v", err)
	}
	if res2.JobsImported != 0 || res2.JobsSkipped != 3 {
		t.Fatalf("second run = %+v, want imported 0 skipped 3", res2)
	}
	if again, _ := repo.List(ctx, "u1"); len(again) != 3 {
		t.Fatalf("tasks after second run = %d", len(again))
	}

	// After the import the old file is inert: changing or deleting it changes
	// nothing in the store.
	delete(files, "agent-a")
	if again, _ := repo.List(ctx, "u1"); len(again) != 3 {
		t.Fatalf("list changed after deleting the legacy file: %d", len(again))
	}
}

func TestCronImportDryRunAndUserFilter(t *testing.T) {
	ctx := context.Background()
	repo := cron.NewMemoryRepo()
	pages := [][]agents.CronAgentRef{
		{{ID: "agent-a", UserID: "u1"}},
		{{ID: "agent-b", UserID: "u2"}},
	}
	raw := legacyFile(t, threeJobs()...)
	var dryOut bytes.Buffer
	deps := cronImportDeps{
		listAgents: pageLister(pages),
		readFile: func(_ context.Context, agentID, _, _ string) (string, bool, error) {
			return raw, true, nil
		},
		repo: repo,
		now:  func() time.Time { return time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC) },
		out:  &dryOut,
	}
	dir := t.TempDir()
	res, err := runCronImport(ctx, deps, cronImportOptions{BackupDir: dir, DryRun: true})
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	// §7.3 step 2: the dry run prints per-agent counts and the total.
	for _, want := range []string{"agent=agent-a jobs=3", "agent=agent-b jobs=3", "agents_total=2"} {
		if !strings.Contains(dryOut.String(), want) {
			t.Errorf("dry-run output missing %q: %q", want, dryOut.String())
		}
	}
	if res.AgentsScanned != 2 || res.JobsImported != 6 || res.JobsSkipped != 0 {
		t.Fatalf("dry run result = %+v", res)
	}
	if tasks, _ := repo.List(ctx, "u1"); len(tasks) != 0 {
		t.Fatalf("dry run wrote %d tasks", len(tasks))
	}
	if res.BackupFile != "" {
		t.Fatalf("dry run wrote a backup file: %s", res.BackupFile)
	}

	// --user imports only that account's agent.
	res, err = runCronImport(ctx, deps, cronImportOptions{BackupDir: dir, User: "u2"})
	if err != nil {
		t.Fatalf("user import: %v", err)
	}
	if res.AgentsScanned != 1 || res.JobsImported != 3 {
		t.Fatalf("user filter result = %+v", res)
	}
	if tasks, _ := repo.List(ctx, "u1"); len(tasks) != 0 {
		t.Fatalf("u1 imported under --user u2: %d", len(tasks))
	}
	if tasks, _ := repo.List(ctx, "u2"); len(tasks) != 3 {
		t.Fatalf("u2 tasks = %d, want 3", len(tasks))
	}
}
