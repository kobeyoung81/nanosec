// Package metrics renders the module's numbers in the Prometheus exposition
// syntax.
//
// Seven metrics, one question each: is the loop moving, how slow, what is queued,
// what failed to dispatch, is the lease too short, is the evaluator unsure, and is
// the HTTP surface healthy. They are declared here so a dashboard can be written
// before the engine exists; a metric that was never touched still renders 0.
package metrics

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
)

// Declaration is one metric family: its name, type and the labels it carries.
type Declaration struct {
	Name   string
	Type   string // counter | gauge | histogram
	Help   string
	Labels []string
}

// Declarations is the card's list. Keep the order stable: the tests compare it.
var Declarations = []Declaration{
	{Name: "business_events_applied_total", Type: "counter", Help: "Events applied by the loop", Labels: []string{"type", "result"}},
	{Name: "business_event_apply_seconds", Type: "histogram", Help: "Time to apply one event", Labels: []string{"type"}},
	{Name: "business_tasks_total", Type: "gauge", Help: "Tasks by state", Labels: []string{"state"}},
	{Name: "business_dispatch_failures_total", Type: "counter", Help: "Failed dispatches", Labels: []string{"reason"}},
	{Name: "business_lease_expired_total", Type: "counter", Help: "Leases that expired", Labels: nil},
	{Name: "business_eval_total", Type: "counter", Help: "Evaluator verdicts", Labels: []string{"evaluator", "verdict"}},
	{Name: "business_http_requests_total", Type: "counter", Help: "HTTP requests", Labels: []string{"route", "method", "status"}},
}

// Registry is a tiny labelled-counter registry. It is not a metrics library: the
// module's surface is seven families and the standard library keeps the image
// dependency-free until the protocol arrives.
type Registry struct {
	mu     sync.Mutex
	series map[string]map[string]float64 // family -> rendered labels -> value
}

// New returns an empty registry with every declared family present.
func New() *Registry {
	r := &Registry{series: map[string]map[string]float64{}}
	for _, d := range Declarations {
		r.series[d.Name] = map[string]float64{}
	}
	return r
}

// Add increments a counter (or sets a gauge, for the one gauge family).
func (r *Registry) Add(name string, labels map[string]string, delta float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fam, ok := r.series[name]
	if !ok {
		fam = map[string]float64{}
		r.series[name] = fam
	}
	fam[renderLabels(labels)] += delta
}

// Set replaces a gauge value.
func (r *Registry) Set(name string, labels map[string]string, v float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fam, ok := r.series[name]
	if !ok {
		fam = map[string]float64{}
		r.series[name] = fam
	}
	fam[renderLabels(labels)] = v
}

// WriteTo renders the exposition syntax. Families come out in declaration order,
// series sorted by label string, so two runs produce the same bytes.
func (r *Registry) WriteTo(w io.Writer) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	var b strings.Builder
	for _, d := range Declarations {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s %s\n", d.Name, d.Help, d.Name, d.Type)
		fam := r.series[d.Name]
		if len(fam) == 0 {
			if len(d.Labels) > 0 {
				// A family with labels renders nothing until it has a series;
				// the exposition syntax allows an empty family.
				continue
			}
			fam = map[string]float64{"": 0}
		}
		keys := make([]string, 0, len(fam))
		for k := range fam {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "%s%s %g\n", d.Name, k, fam[k])
		}
	}
	n, err := io.WriteString(w, b.String())
	return int64(n), err
}

func renderLabels(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf(`%s="%s"`, k, escape(labels[k])))
	}
	return "{" + strings.Join(parts, ",") + "}"
}

func escape(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, "\n", `\n`)
	return strings.ReplaceAll(v, `"`, `\"`)
}
