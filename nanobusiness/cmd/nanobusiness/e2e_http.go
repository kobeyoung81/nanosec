package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
)

// httpE2E drives one published workflow through the real HTTP surface: start,
// claim, submit, until the instance reaches $end. It is the wiring proof the
// in-memory e2e cannot give: the same round trip a browser or an agent makes.
type httpE2E struct {
	base   string
	token  string
	client *http.Client
}

type e2eTask struct {
	ID       string              `json:"id"`
	TaskKey  string              `json:"task_key"`
	State    string              `json:"state"`
	Outcome  string              `json:"outcome"`
	Attempts int                 `json:"attempts"`
	Spec     *e2eSpec            `json:"task_spec"`
	Next     map[string][]string `json:"next"`
}

type e2eSpec struct {
	Preset string     `json:"preset"`
	Title  string     `json:"title"`
	Writes []e2eAsset `json:"writes"`
}

type e2eAsset struct {
	Asset string `json:"asset"`
}

type e2eInstance struct {
	Workflow struct {
		ID    string `json:"id"`
		State string `json:"state"`
	} `json:"workflow"`
	Tasks []e2eTask `json:"tasks"`
}

// taskResult is what claim and submit answer: one task, its definition and the
// outcomes the graph accepts. The three are siblings, not nested.
type taskResult struct {
	Task e2eTask             `json:"task"`
	Spec *e2eSpec            `json:"task_spec"`
	Next map[string][]string `json:"next"`
}

func (h *httpE2E) call(method, path string, body any, into any) (int, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, strings.TrimRight(h.base, "/")+path, reader)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+h.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := h.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if into != nil && res.StatusCode < 300 {
		if err := json.Unmarshal(raw, into); err != nil {
			return res.StatusCode, fmt.Errorf("decode %s: %w", path, err)
		}
	}
	if res.StatusCode >= 300 {
		msg := string(raw)
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return res.StatusCode, fmt.Errorf("%s %s: %d %s", method, path, res.StatusCode, msg)
	}
	return res.StatusCode, nil
}

func e2eHTTP(args []string) int {
	base, token, buID, workflowID := "", os.Getenv("BU_TOKEN"), "product_line_a", "prd_delivery"
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--http":
			if i+1 < len(args) {
				base, i = args[i+1], i+1
			}
		case "--token":
			if i+1 < len(args) {
				token, i = args[i+1], i+1
			}
		case "--bu":
			if i+1 < len(args) {
				buID, i = args[i+1], i+1
			}
		case "--workflow":
			if i+1 < len(args) {
				workflowID, i = args[i+1], i+1
			}
		}
	}
	if base == "" || token == "" {
		fmt.Fprintln(os.Stderr, "usage: e2e --http <base> [--token <jwt>] [--bu id] [--workflow id] (or BU_TOKEN)")
		return exitUsage
	}
	h := &httpE2E{base: base, token: token, client: &http.Client{Timeout: 30 * time.Second}}

	// Publish first: an instance always runs a frozen version.
	var version struct {
		ID     string `json:"id"`
		Number int    `json:"number"`
	}
	if _, err := h.call("POST", "/api/v1/bu/business-units/"+buID+"/workflows/"+workflowID+"/publish", nil, &version); err != nil {
		fmt.Fprintf(os.Stderr, "publish: %v\n", err)
		return exitFailure
	}

	var started e2eInstance
	if _, err := h.call("POST", "/api/v1/bu/workflows", map[string]any{
		"bu_id": buID, "workflow_id": workflowID,
		"parameters":      map[string]any{"client": "e2e-client"},
		"idempotency_key": fmt.Sprintf("e2e-%d", time.Now().UnixNano()),
	}, &started); err != nil {
		fmt.Fprintf(os.Stderr, "start: %v\n", err)
		return exitFailure
	}
	if started.Workflow.ID == "" {
		fmt.Fprintln(os.Stderr, "start returned no workflow id")
		return exitFailure
	}

	visits := map[string]int{}
	reworks := 0
	var order []string
	inst := started
	for step := 0; step < 400; step++ {
		if inst.Workflow.State == "completed" {
			break
		}
		task, ok := nextReady(inst.Tasks)
		if !ok {
			break
		}
		var claimed taskResult
		if _, err := h.call("POST", "/api/v1/bu/tasks/"+task.ID+"/claim", nil, &claimed); err != nil {
			fmt.Fprintf(os.Stderr, "claim %s: %v\n", task.TaskKey, err)
			return exitFailure
		}
		spec := claimed.Spec
		if spec == nil {
			spec = task.Spec
		}
		next := claimed.Next
		outcome := "done"
		if spec != nil && spec.Preset == "review" {
			outcome = "approved"
			if revisable(next) && visits[task.TaskKey] == 0 && reworks < 2 {
				outcome = "revise"
			}
		}
		visits[task.TaskKey]++

		assets := []string{}
		if spec != nil {
			for _, w := range spec.Writes {
				assets = append(assets, w.Asset)
			}
		}
		var submitted taskResult
		if _, err := h.call("POST", "/api/v1/bu/tasks/"+task.ID+"/submit", map[string]any{
			"outcome": outcome, "assets": assets, "comment": "e2e",
		}, &submitted); err != nil {
			fmt.Fprintf(os.Stderr, "submit %s (%s): %v\n", task.TaskKey, outcome, err)
			return exitFailure
		}
		if outcome == "revise" {
			reworks++
		}
		order = append(order, task.TaskKey)
		if _, err := h.call("GET", "/api/v1/bu/workflows/"+inst.Workflow.ID, nil, &inst); err != nil {
			fmt.Fprintf(os.Stderr, "refresh: %v\n", err)
			return exitFailure
		}
	}

	completed := 0
	for _, t := range inst.Tasks {
		if t.State == "completed" {
			completed++
		}
	}
	// Production ends at the test review; release and its parallel safety branch
	// are their own workflow now, so the check is completion plus the rework
	// paths the definition declares.
	ok := inst.Workflow.State == "completed" && completed == len(inst.Tasks) && reworks >= 2
	row := map[string]any{
		"workflow": workflowID, "instance": inst.Workflow.ID, "version": version.ID,
		"tasks": len(inst.Tasks), "completed": completed,
		"ended": inst.Workflow.State == "completed", "reworks": reworks,
		"ok": ok, "order": order,
	}
	raw, _ := json.Marshal(row)
	fmt.Println(string(raw))
	if !ok {
		return exitFailure
	}
	return exitOK
}

func nextReady(tasks []e2eTask) (e2eTask, bool) {
	ready := make([]e2eTask, 0, len(tasks))
	for _, t := range tasks {
		if t.State == "ready" {
			ready = append(ready, t)
		}
	}
	if len(ready) == 0 {
		return e2eTask{}, false
	}
	sort.Slice(ready, func(i, j int) bool { return ready[i].TaskKey < ready[j].TaskKey })
	return ready[0], true
}

func indexOf(order []string, key string) int {
	for i, v := range order {
		if v == key {
			return i
		}
	}
	return -1
}

// revisable reports whether a revise outcome has somewhere to go. Submitting an
// outcome with no edge would complete the task and stall the instance.
func revisable(next map[string][]string) bool {
	for _, target := range next["revise"] {
		if target != "" && target != "$end" {
			return true
		}
	}
	return false
}
