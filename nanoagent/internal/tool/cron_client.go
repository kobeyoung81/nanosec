package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// The platform client behind the cron and cron_admin tools.
//
// A scheduled task used to live in agent/cron.json and be fired by a loop in
// this process. It now lives in the workspace module's workspace_cron_tasks and
// is fired by the platform dispatcher (design §2.3–2.4). The tools therefore talk
// to the workspace's internal HTTP surface: X-Nanowork-Agent-ID names the caller
// and the same internal token the other cross-module calls carry.

// CronSchedule is the trigger rule view shared with the workspace (C-02).
type CronSchedule struct {
	Kind    string `json:"kind"`
	EveryMS *int64 `json:"every_ms,omitempty"`
	Expr    string `json:"expr,omitempty"`
	AtMS    *int64 `json:"at_ms,omitempty"`
}

// CronState is the runtime state view (C-01).
type CronState struct {
	NextRunAtMS *int64 `json:"next_run_at_ms,omitempty"`
	LastRunAtMS *int64 `json:"last_run_at_ms,omitempty"`
	LastStatus  string `json:"last_status,omitempty"`
	LastError   string `json:"last_error,omitempty"`
}

// CronTask is one scheduled task as the workspace returns it.
type CronTask struct {
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	Message   string       `json:"message"`
	AgentID   string       `json:"agent_id"`
	Schedule  CronSchedule `json:"schedule"`
	Mode      string       `json:"mode"`
	Enabled   bool         `json:"enabled"`
	State     CronState    `json:"state"`
	Channel   string       `json:"channel"`
	ChatID    string       `json:"chat_id"`
	CreatedAt string       `json:"created_at"`
	UpdatedAt string       `json:"updated_at"`
}

// CronCreate is the body of a create request.
type CronCreate struct {
	Name     string       `json:"name"`
	Message  string       `json:"message"`
	AgentID  string       `json:"agent_id,omitempty"`
	Schedule CronSchedule `json:"schedule"`
	Mode     string       `json:"mode"`
	Enabled  *bool        `json:"enabled,omitempty"`
}

// CronUpdate is the body of an update request: absent fields stay untouched.
type CronUpdate struct {
	Name     *string       `json:"name,omitempty"`
	Message  *string       `json:"message,omitempty"`
	AgentID  *string       `json:"agent_id,omitempty"`
	Schedule *CronSchedule `json:"schedule,omitempty"`
	Mode     *string       `json:"mode,omitempty"`
	Enabled  *bool         `json:"enabled,omitempty"`
}

// CronAPI is the platform half the cron tools use (C-11/C-12).
type CronAPI interface {
	List(ctx context.Context) ([]CronTask, error)
	Get(ctx context.Context, id string) (*CronTask, error)
	Create(ctx context.Context, in CronCreate) (*CronTask, error)
	Update(ctx context.Context, id string, patch CronUpdate) (*CronTask, error)
	Remove(ctx context.Context, id string) error
	SetEnabled(ctx context.Context, id string, enabled bool) (*CronTask, error)
}

// CronPlatformClient calls the workspace's internal scheduled-task routes.
type CronPlatformClient struct {
	BaseURL string
	Token   string
	AgentID string
	// Channel is what a new task's conversation is created on.
	Channel string
	// Admin selects /internal/v1/cron/admin/tasks instead of the self path.
	Admin bool
	HTTP  *http.Client
}

// NewCronPlatformClient builds the self-scope client for one agent.
func NewCronPlatformClient(baseURL, token, agentID string) *CronPlatformClient {
	return &CronPlatformClient{
		BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		Token:   token,
		AgentID: agentID,
		Channel: "web",
		HTTP:    &http.Client{Timeout: 15 * time.Second},
	}
}

// SetChannel records the conversation channel the tool is called from.
func (c *CronPlatformClient) SetChannel(channel string) {
	if strings.TrimSpace(channel) != "" {
		c.Channel = strings.TrimSpace(channel)
	}
}

func (c *CronPlatformClient) tasksPath() string {
	if c.Admin {
		return c.BaseURL + "/internal/v1/cron/admin/tasks"
	}
	return c.BaseURL + "/internal/v1/cron/tasks"
}

func (c *CronPlatformClient) do(ctx context.Context, method, target string, body any) ([]byte, int, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	req.Header.Set("X-Nanowork-Agent-ID", c.AgentID)
	if c.Channel != "" {
		req.Header.Set("X-Nanowork-Channel", c.Channel)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("ask workspace about scheduled tasks: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return raw, resp.StatusCode, nil
}

func cronAPIError(status int, raw []byte) error {
	var envelope struct {
		Code  string `json:"code"`
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &envelope) == nil && (envelope.Code != "" || envelope.Error != "") {
		if envelope.Code != "" {
			return fmt.Errorf("%s: %s", envelope.Code, envelope.Error)
		}
		return fmt.Errorf("%s", envelope.Error)
	}
	return fmt.Errorf("workspace answered %d: %s", status, strings.TrimSpace(string(raw)))
}

func decodeTask(raw []byte) (*CronTask, error) {
	var payload struct {
		Task *CronTask `json:"task"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil || payload.Task == nil {
		return nil, fmt.Errorf("workspace returned no task")
	}
	return payload.Task, nil
}

// List returns the tasks the client can see.
func (c *CronPlatformClient) List(ctx context.Context) ([]CronTask, error) {
	raw, status, err := c.do(ctx, http.MethodGet, c.tasksPath(), nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, cronAPIError(status, raw)
	}
	var payload struct {
		Tasks []CronTask `json:"tasks"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("decode scheduled tasks: %w", err)
	}
	return payload.Tasks, nil
}

// Get returns one task.
func (c *CronPlatformClient) Get(ctx context.Context, id string) (*CronTask, error) {
	raw, status, err := c.do(ctx, http.MethodGet, c.tasksPath()+"/"+url.PathEscape(id), nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, cronAPIError(status, raw)
	}
	return decodeTask(raw)
}

// Create adds a task.
func (c *CronPlatformClient) Create(ctx context.Context, in CronCreate) (*CronTask, error) {
	raw, status, err := c.do(ctx, http.MethodPost, c.tasksPath(), in)
	if err != nil {
		return nil, err
	}
	if status != http.StatusCreated {
		return nil, cronAPIError(status, raw)
	}
	return decodeTask(raw)
}

// Update edits a task.
func (c *CronPlatformClient) Update(ctx context.Context, id string, patch CronUpdate) (*CronTask, error) {
	raw, status, err := c.do(ctx, http.MethodPut, c.tasksPath()+"/"+url.PathEscape(id), patch)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, cronAPIError(status, raw)
	}
	return decodeTask(raw)
}

// Remove deletes a task.
func (c *CronPlatformClient) Remove(ctx context.Context, id string) error {
	raw, status, err := c.do(ctx, http.MethodDelete, c.tasksPath()+"/"+url.PathEscape(id), nil)
	if err != nil {
		return err
	}
	if status != http.StatusNoContent && status != http.StatusOK {
		return cronAPIError(status, raw)
	}
	return nil
}

// SetEnabled enables or disables a task.
func (c *CronPlatformClient) SetEnabled(ctx context.Context, id string, enabled bool) (*CronTask, error) {
	action := "disable"
	if enabled {
		action = "enable"
	}
	raw, status, err := c.do(ctx, http.MethodPost, c.tasksPath()+"/"+url.PathEscape(id)+"/"+action, nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, cronAPIError(status, raw)
	}
	return decodeTask(raw)
}
