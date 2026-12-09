package service

import (
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

func TestExtractSummary_TakesTheSectionOnly(t *testing.T) {
	body := "# 架构\n\n正文很长。\n\n## 给下游的摘要\n\n- 路由是 GET /x\n- 组件叫 AssetVerdict\n\n## 风险\n- 无\n"
	got := extractSummary(body)
	if !strings.Contains(got, "路由是 GET /x") || !strings.Contains(got, "AssetVerdict") {
		t.Fatalf("summary = %q", got)
	}
	if strings.Contains(got, "风险") {
		t.Fatalf("summary ran past its section: %q", got)
	}
}

func TestExtractSummary_NoSectionIsEmpty(t *testing.T) {
	if got := extractSummary("# 只有正文\n\n没有摘要节。"); got != "" {
		t.Fatalf("want empty, got %q", got)
	}
}

func TestExtractSummary_CapsLongSections(t *testing.T) {
	long := strings.Repeat("很长的摘要内容。", 100)
	got := extractSummary("## 给下游的摘要\n" + long)
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("want a truncation marker, got %q", got[len(got)-10:])
	}
	if n := len([]rune(got)); n > 201 {
		t.Fatalf("summary is %d runes, want <= 201", n)
	}
}

func TestRenderTaskBrief_CarriesTheDefinitionAndUpstream(t *testing.T) {
	wf := &store.Workflow{
		ID: "wf_1", BUID: "bu", WorkflowID: "flow",
		AssetBindings: map[string]spec.AssetBinding{
			"standards": {Asset: "standards", Read: &spec.Locator{Type: "artifact", Artifact: &spec.ArtifactRef{Space: "s", ID: "a1", Seq: 2}}},
		},
	}
	task := &store.Task{ID: "wf_1:D1", Key: "D1"}
	def := &spec.Task{
		ID: "D1", Title: "架构设计", Grant: "role:architect",
		Prompt: "只写关键决策，不超过 2000 字。",
		Reads:  []spec.AssetRef{{Asset: "requirements"}},
		Writes: []spec.AssetRef{{Asset: "architecture"}},
		Intent: spec.Intent{Text: "architecture 有修订"},
	}
	out := renderTaskBrief(wf, task, def, spec.Workflow{}, map[string]string{
		"requirements": "五条验收标准，见需求文档第 4 节",
	})

	for _, want := range []string{
		"本任务要求：", "只写关键决策",
		"上游要点：", "requirements：五条验收标准",
		"固定输入：", "standards：作品库 a1（seq 2）",
		"task_submit",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("brief is missing %q:\n%s", want, out)
		}
	}
}

func TestRenderTaskBrief_TruncatesAtTheCeiling(t *testing.T) {
	def := &spec.Task{ID: "D1", Grant: "role:a", Prompt: strings.Repeat("很长。", 3000)}
	out := renderTaskBrief(&store.Workflow{ID: "wf", BUID: "bu"}, &store.Task{ID: "wf:D1"}, def, spec.Workflow{}, nil)
	if len(out) > briefMaxBytes+64 {
		t.Fatalf("brief is %d bytes, want around %d", len(out), briefMaxBytes)
	}
	if !strings.Contains(out, "简报已截断") {
		t.Fatal("truncated brief does not say so")
	}
}

// A delivery that only talks about the convention must not be summarised from
// the sentence that mentions it. This is the brief that exposed it: its "目标"
// section explains what "给下游的摘要" means, and the first extractor took the
// rest of the document as the summary.
func TestExtractSummary_IgnoresAProseMention(t *testing.T) {
	body := "目标\n任务详情里显示要点，来自该资产最后一节「给下游的摘要」。\n\n验收\n- 有就显示\n"
	if got := extractSummary(body); got != "" {
		t.Fatalf("prose mention produced a summary: %q", got)
	}
}
