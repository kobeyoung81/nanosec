package metrics

import (
	"strings"
	"testing"
)

func TestAllSevenFamiliesRender(t *testing.T) {
	r := New()
	var b strings.Builder
	if _, err := r.WriteTo(&b); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, d := range Declarations {
		if !strings.Contains(out, "# TYPE "+d.Name+" ") {
			t.Fatalf("missing family %s", d.Name)
		}
	}
}

func TestGaugeSeriesRenderSorted(t *testing.T) {
	r := New()
	r.Set("business_tasks_total", map[string]string{"state": "ready"}, 2)
	r.Set("business_tasks_total", map[string]string{"state": "blocked"}, 1)
	var b strings.Builder
	r.WriteTo(&b)
	lines := []string{}
	for _, l := range strings.Split(b.String(), "\n") {
		if strings.HasPrefix(l, "business_tasks_total{") {
			lines = append(lines, l)
		}
	}
	if len(lines) != 2 || !strings.Contains(lines[0], `state="blocked"`) || !strings.Contains(lines[1], `state="ready"`) {
		t.Fatalf("want blocked then ready, got %v", lines)
	}
}

func TestLabelValuesAreEscaped(t *testing.T) {
	r := New()
	r.Add("business_eval_total", map[string]string{"evaluator": `a"b`, "verdict": "unknown"}, 1)
	var b strings.Builder
	r.WriteTo(&b)
	if !strings.Contains(b.String(), `evaluator="a\"b"`) {
		t.Fatalf("quote not escaped: %s", b.String())
	}
}

func TestAddIsMonotonic(t *testing.T) {
	r := New()
	labels := map[string]string{"type": "task.completed", "result": "ok"}
	r.Add("business_events_applied_total", labels, 1)
	r.Add("business_events_applied_total", labels, 1)
	var b strings.Builder
	r.WriteTo(&b)
	if !strings.Contains(b.String(), `business_events_applied_total{result="ok",type="task.completed"} 2`) {
		t.Fatalf("counter did not add: %s", b.String())
	}
}
