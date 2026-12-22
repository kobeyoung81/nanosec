package main

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/agents"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/config"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/cron"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/tunnel"
)

// The old agent/cron.json file format (nanoagent/internal/cron/service.go and
// job.go before the container scheduler was deleted). The importer keeps the
// exact JSON names so the backup shows the source verbatim (C-13).
type legacyCronFile struct {
	Version int             `json:"version"`
	Jobs    []legacyCronJob `json:"jobs"`
}

// The camelCase names are the old on-disk format; the API's view is
// snake_case, and mapLegacyJob is the one place they meet.
type legacyCronSchedule struct {
	Kind    string `json:"kind"`
	AtMS    *int64 `json:"atMs,omitempty"`
	EveryMS *int64 `json:"everyMs,omitempty"`
	Expr    string `json:"expr,omitempty"`
}

type legacyCronPayload struct {
	Message string `json:"message"`
	Channel string `json:"channel,omitempty"`
	ChatID  string `json:"chatId,omitempty"`
	Mode    string `json:"mode,omitempty"`
}

type legacyCronState struct {
	NextRunAtMS *int64 `json:"nextRunAtMs,omitempty"`
	LastRunAtMS *int64 `json:"lastRunAtMs,omitempty"`
	LastStatus  string `json:"lastStatus,omitempty"`
	LastError   string `json:"lastError,omitempty"`
}

type legacyCronJob struct {
	ID             string             `json:"id"`
	Name           string             `json:"name"`
	Enabled        bool               `json:"enabled"`
	Schedule       legacyCronSchedule `json:"schedule"`
	Payload        legacyCronPayload  `json:"payload"`
	State          legacyCronState    `json:"state"`
	CreatedAtMS    int64              `json:"createdAtMs"`
	UpdatedAtMS    int64              `json:"updatedAtMs"`
	DeleteAfterRun bool               `json:"deleteAfterRun"`
}

type cronImportDeps struct {
	listAgents func(ctx context.Context, cursor string, limit int) ([]agents.CronAgentRef, string, error)
	readFile   func(ctx context.Context, agentID, userID, path string) (string, bool, error)
	repo       cron.Repo
	now        func() time.Time
	out        io.Writer
}

type cronImportOptions struct {
	BackupDir string
	User      string
	DryRun    bool
	Limit     int
}

type cronImportResult struct {
	AgentsScanned int
	JobsImported  int
	JobsSkipped   int
	BackupFile    string
}

type cronImportAgentReport struct {
	AgentID string          `json:"agent_id"`
	UserID  string          `json:"user_id"`
	Source  string          `json:"source"`
	Error   string          `json:"error,omitempty"`
	Jobs    []cronImportJob `json:"jobs"`
}

type cronImportJob struct {
	Raw    legacyCronJob `json:"raw"`
	Mapped *cron.Task    `json:"mapped"`
}

type cronImportReport struct {
	ImportedAt string                  `json:"imported_at"`
	Counts     cronImportResult        `json:"counts"`
	Agents     []cronImportAgentReport `json:"agents"`
}

const legacyCronPath = "agent/cron.json"

// cronImport implements `nanoworkspace cron import --backup-dir <dir>
// [--user <id>] [--dry-run]` (C-14).
func cronImport(args []string) error {
	fs := flag.NewFlagSet("cron import", flag.ContinueOnError)
	backupDir := fs.String("backup-dir", "", "directory for the import report (required)")
	user := fs.String("user", "", "import only this account's agents (default: every account)")
	dry := fs.Bool("dry-run", false, "read and report without writing")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *backupDir == "" {
		return fmt.Errorf("--backup-dir <dir> is required")
	}
	cfg := config.Load()
	ctx := context.Background()
	st, err := openStore(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close(context.Background()) }()

	portal := agents.New(cfg.PortalURL, cfg.InternalToken)
	tunnels := tunnel.New(cfg.ProvisionerURL, cfg.BusURL, cfg.InternalToken)
	deps := cronImportDeps{
		listAgents: portal.CronImportAgents,
		readFile:   tunnelCronFileReader(tunnels),
		repo:       cron.NewMongoRepo(st.DB()),
		now:        time.Now,
		out:        os.Stdout,
	}
	res, err := runCronImport(ctx, deps, cronImportOptions{
		BackupDir: *backupDir, User: *user, DryRun: *dry, Limit: 100,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(deps.out, "agents_scanned=%d jobs_imported=%d jobs_skipped=%d\n",
		res.AgentsScanned, res.JobsImported, res.JobsSkipped)
	return nil
}

func tunnelCronFileReader(tunnels *tunnel.Client) func(ctx context.Context, agentID, userID, path string) (string, bool, error) {
	return func(ctx context.Context, agentID, userID, path string) (string, bool, error) {
		if tunnels == nil {
			return "", false, fmt.Errorf("no tunnel client")
		}
		req := nanoprotocol.TunnelRequest{
			Method:  http.MethodGet,
			Path:    "/api/v1/files/" + url.PathEscape(agentID) + "/content?path=" + url.QueryEscape(path),
			Headers: map[string][]string{},
		}
		resp, err := tunnels.Do(ctx, userID, req)
		if err != nil {
			return "", false, err
		}
		if resp.Status == http.StatusNotFound {
			return "", false, nil
		}
		if resp.Status != http.StatusOK {
			return "", false, fmt.Errorf("tunnel answered %d", resp.Status)
		}
		return string(resp.Body), true, nil
	}
}

// runCronImport walks the portal's cursor-paginated agents (C-18), reads each
// agent's legacy agent/cron.json through the tunnel, maps the jobs (C-13) and
// upserts them idempotently by the derived id (C-10).
func runCronImport(ctx context.Context, deps cronImportDeps, opts cronImportOptions) (cronImportResult, error) {
	var res cronImportResult
	if deps.out == nil {
		deps.out = io.Discard
	}
	if deps.now == nil {
		deps.now = time.Now
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = 100
	}
	importAt := deps.now().UTC()
	report := cronImportReport{ImportedAt: importAt.Format(time.RFC3339)}

	// §7.3 step 2: a dry run prints each agent's job count and the total so the
	// operator can compare it with what the real run will report.
	printAgent := func(agentReport cronImportAgentReport) {
		if opts.DryRun {
			fmt.Fprintf(deps.out, "agent=%s jobs=%d\n", agentReport.AgentID, len(agentReport.Jobs))
		}
	}

	cursor := ""
	seen := map[string]bool{}
	for {
		refs, next, err := deps.listAgents(ctx, cursor, limit)
		if err != nil {
			return res, fmt.Errorf("list agents: %w", err)
		}
		for _, ref := range refs {
			if seen[ref.ID] {
				continue
			}
			seen[ref.ID] = true
			if opts.User != "" && ref.UserID != opts.User {
				continue
			}
			res.AgentsScanned++
			agentReport := cronImportAgentReport{AgentID: ref.ID, UserID: ref.UserID, Source: legacyCronPath, Jobs: []cronImportJob{}}
			raw, found, err := deps.readFile(ctx, ref.ID, ref.UserID, legacyCronPath)
			if err != nil {
				agentReport.Error = err.Error()
				report.Agents = append(report.Agents, agentReport)
				printAgent(agentReport)
				continue
			}
			if !found {
				// An agent that never scheduled anything has no file.
				report.Agents = append(report.Agents, agentReport)
				printAgent(agentReport)
				continue
			}
			var persisted legacyCronFile
			if err := json.Unmarshal([]byte(raw), &persisted); err != nil {
				agentReport.Error = "parse " + legacyCronPath + ": " + err.Error()
				report.Agents = append(report.Agents, agentReport)
				printAgent(agentReport)
				continue
			}
			for _, job := range persisted.Jobs {
				mapped := mapLegacyJob(ref, job, importAt)
				agentReport.Jobs = append(agentReport.Jobs, cronImportJob{Raw: job, Mapped: mapped})
				_, getErr := deps.repo.Get(ctx, ref.UserID, mapped.ID)
				if getErr == nil {
					res.JobsSkipped++
					continue
				}
				if !errors.Is(getErr, cron.ErrNotFound) {
					return res, fmt.Errorf("check imported task %s: %w", mapped.ID, getErr)
				}
				if opts.DryRun {
					res.JobsImported++
					continue
				}
				if err := deps.repo.Create(ctx, mapped); err != nil {
					return res, fmt.Errorf("import task %s: %w", mapped.ID, err)
				}
				res.JobsImported++
			}
			report.Agents = append(report.Agents, agentReport)
			printAgent(agentReport)
		}
		if next == "" || next == cursor {
			break
		}
		cursor = next
	}

	if opts.DryRun {
		fmt.Fprintf(deps.out, "agents_total=%d\n", res.AgentsScanned)
	}
	if !opts.DryRun {
		report.Counts = res
		if err := os.MkdirAll(opts.BackupDir, 0o755); err != nil {
			return res, fmt.Errorf("create backup dir: %w", err)
		}
		path := filepath.Join(opts.BackupDir, "cron-import-"+importAt.Format("20060102T150405Z")+".json")
		raw, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return res, fmt.Errorf("encode import report: %w", err)
		}
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			return res, fmt.Errorf("write import report: %w", err)
		}
		res.BackupFile = path
	}
	return res, nil
}

// mapLegacyJob applies C-13 field by field. The id is derived from
// (agent_id, old job id) so a second run of the import skips the same rows.
func mapLegacyJob(ref agents.CronAgentRef, job legacyCronJob, importAt time.Time) *cron.Task {
	sum := sha1.Sum([]byte(ref.ID + ":" + job.ID))
	id := "cron-mig-" + hex.EncodeToString(sum[:])[:8]
	createdAt := importAt
	if job.CreatedAtMS > 0 {
		createdAt = time.UnixMilli(job.CreatedAtMS).UTC()
	}
	updatedAt := importAt
	if job.UpdatedAtMS > 0 {
		updatedAt = time.UnixMilli(job.UpdatedAtMS).UTC()
	}
	mode := job.Payload.Mode
	if strings.TrimSpace(mode) == "follow" {
		mode = ""
	}
	task := &cron.Task{
		ID:      id,
		UserID:  ref.UserID,
		AgentID: ref.ID,
		Name:    job.Name,
		Message: job.Payload.Message,
		Channel: job.Payload.Channel,
		ChatID:  job.Payload.ChatID,
		Schedule: cron.Schedule{
			Kind:    job.Schedule.Kind,
			EveryMS: copyInt64(job.Schedule.EveryMS),
			Expr:    job.Schedule.Expr,
			AtMS:    copyInt64(job.Schedule.AtMS),
		},
		Mode:    mode,
		Enabled: job.Enabled,
		State: cron.State{
			NextRunAtMS: copyInt64(job.State.NextRunAtMS),
			LastRunAtMS: copyInt64(job.State.LastRunAtMS),
			LastStatus:  job.State.LastStatus,
			LastError:   job.State.LastError,
		},
		CreatedAt: createdAt,
		UpdatedAt: updatedAt,
	}
	return task
}

func copyInt64(v *int64) *int64 {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}
