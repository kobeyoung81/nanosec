package service

import (
	"fmt"
	"strconv"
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
	}, "")

	for _, want := range []string{
		"本任务要求：", "只写关键决策",
		"上游要点：", "requirements：五条验收标准",
		"完成条件：architecture 有修订",
		"要写：architecture（先 asset_put，再 task_submit）",
		"task_submit",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("brief is missing %q:\n%s", want, out)
		}
	}
}

// "固定输入" is the task's own reads, not every asset the unit bound: a big unit
// binds a dozen assets and only a couple of them belong to this task.
func TestBrief_FixedInputsAreTheReads(t *testing.T) {
	wf := &store.Workflow{
		ID: "wf_1", BUID: "bu", WorkflowID: "flow",
		AssetBindings: map[string]spec.AssetBinding{
			"brief":      {Asset: "brief", Read: &spec.Locator{Type: "inline", Text: "x"}},
			"baseline":   {Asset: "baseline", Read: &spec.Locator{Type: "inline", Text: "y"}},
			"unused_std": {Asset: "unused_std", Read: &spec.Locator{Type: "inline", Text: "z"}},
			"unused_env": {Asset: "unused_env", Read: &spec.Locator{Type: "inline", Text: "z"}},
			"unused_a":   {Asset: "unused_a", Read: &spec.Locator{Type: "inline", Text: "z"}},
			"unused_b":   {Asset: "unused_b", Read: &spec.Locator{Type: "inline", Text: "z"}},
			"unused_c":   {Asset: "unused_c", Read: &spec.Locator{Type: "inline", Text: "z"}},
			"unused_d":   {Asset: "unused_d", Read: &spec.Locator{Type: "inline", Text: "z"}},
		},
	}
	task := &store.Task{ID: "wf_1:I1", Key: "I1"}
	def := &spec.Task{
		ID: "I1", Title: "实现", Grant: "role:engineer",
		Reads:  []spec.AssetRef{{Asset: "brief"}, {Asset: "baseline"}},
		Writes: []spec.AssetRef{{Asset: "source"}},
		Intent: spec.Intent{Text: "实现完成"},
	}
	out := renderTaskBrief(wf, task, def, spec.Workflow{}, nil, "")

	section := out[strings.Index(out, "固定输入："):]
	section = section[:strings.Index(section, "\n完成任务的唯一方式")]
	if n := strings.Count(section, "\n- "); n != 2 {
		t.Fatalf("fixed inputs has %d entries, want 2:\n%s", n, section)
	}
	for _, want := range []string{"- brief：", "- baseline："} {
		if !strings.Contains(section, want) {
			t.Fatalf("fixed inputs is missing %q:\n%s", want, section)
		}
	}
	for _, unwanted := range []string{"unused_std", "unused_env", "unused_a", "unused_b", "unused_c", "unused_d"} {
		if strings.Contains(out, unwanted) {
			t.Fatalf("brief mentions %q, which this task does not read:\n%s", unwanted, out)
		}
	}
}

// An asset this run produces has no address yet; saying so is what tells the
// agent to call asset_get instead of hunting for a binding that never existed.
func TestBrief_FixedInputSaysWhenItIsProducedInside(t *testing.T) {
	wf := &store.Workflow{ID: "wf_1", BUID: "bu", WorkflowID: "flow"}
	def := &spec.Task{ID: "R2", Title: "需求", Grant: "role:po",
		Reads:  []spec.AssetRef{{Asset: "requirements"}},
		Writes: []spec.AssetRef{{Asset: "brief"}},
		Intent: spec.Intent{Text: "brief 有修订"},
	}
	out := renderTaskBrief(wf, &store.Task{ID: "wf_1:R2"}, def, spec.Workflow{}, nil, "")
	if !strings.Contains(out, "- requirements：本流程内产出（先 asset_get）") {
		t.Fatalf("brief does not say the input is produced inside:\n%s", out)
	}
}

// The ceiling is a size, not a permission to drop the instructions: a long
// prompt loses whole lines, "完成条件" and "要写" survive intact.
func TestBrief_LimitAndMandatorySections(t *testing.T) {
	short := &spec.Task{ID: "D1", Title: "设计", Grant: "role:a",
		Prompt: "一句话。",
		Reads:  []spec.AssetRef{{Asset: "requirements"}},
		Writes: []spec.AssetRef{{Asset: "architecture"}},
		Intent: spec.Intent{Text: "architecture 有修订"},
	}
	out := renderTaskBrief(&store.Workflow{ID: "wf", BUID: "bu", WorkflowID: "flow"}, &store.Task{ID: "wf:D1"}, short, spec.Workflow{}, map[string]string{"requirements": "要点"}, "")
	for _, want := range []string{"【业务单元任务】", "任务已派给你", "要读：", "要写：", "完成条件：", "本任务要求：", "上游要点：", "固定输入：", "完成任务的唯一方式"} {
		if !strings.Contains(out, want) {
			t.Fatalf("short brief is missing %q:\n%s", want, out)
		}
	}

	var lines []string
	for i := 0; i < 400; i++ {
		lines = append(lines, "这是第 "+strconv.Itoa(i)+" 行要求，长度足够把简报撑到上限之外，但仍然是一行完整的话。")
	}
	long := &spec.Task{ID: "D1", Title: "设计", Grant: "role:a",
		Prompt: strings.Join(lines, "\n"),
		Reads:  []spec.AssetRef{{Asset: "requirements"}},
		Writes: []spec.AssetRef{{Asset: "architecture"}},
		Intent: spec.Intent{Text: "architecture 有修订"},
	}
	out = renderTaskBrief(&store.Workflow{ID: "wf", BUID: "bu", WorkflowID: "flow"}, &store.Task{ID: "wf:D1"}, long, spec.Workflow{}, nil, "")
	if len(out) > briefMaxBytes {
		t.Fatalf("long brief is %d bytes, want <= %d", len(out), briefMaxBytes)
	}
	for _, want := range []string{"完成条件：architecture 有修订", "要写：architecture（先 asset_put，再 task_submit）", "（已省略 "} {
		if !strings.Contains(out, want) {
			t.Fatalf("long brief is missing %q:\n%s", want, out)
		}
	}

	// A mandatory section that is itself over the ceiling is written whole: the
	// cap never wins over "要写".
	var reads []spec.AssetRef
	for i := 0; i < 900; i++ {
		reads = append(reads, spec.AssetRef{Asset: "asset_" + strconv.Itoa(i) + "_with_a_long_name"})
	}
	huge := &spec.Task{ID: "D1", Title: "设计", Grant: "role:a",
		Reads:  reads,
		Writes: []spec.AssetRef{{Asset: "architecture"}},
		Intent: spec.Intent{Text: "architecture 有修订"},
	}
	out = renderTaskBrief(&store.Workflow{ID: "wf", BUID: "bu", WorkflowID: "flow"}, &store.Task{ID: "wf:D1"}, huge, spec.Workflow{}, nil, "")
	if len(out) <= briefMaxBytes {
		t.Fatalf("brief is %d bytes; the mandatory section should have carried it over %d", len(out), briefMaxBytes)
	}
	for _, want := range []string{"完成条件：architecture 有修订", "要写：architecture（先 asset_put，再 task_submit）"} {
		if !strings.Contains(out, want) {
			t.Fatalf("over-long brief lost %q", want)
		}
	}
}

// A section that does not fit is dropped with its heading and a count, never
// silently: T3 reproduced a long prompt pushing "固定输入" out of the brief
// without a trace, and the agent then had no idea what to read.
func TestBrief_KeepsTheHeadingWhenASectionIsDropped(t *testing.T) {
	var lines []string
	for i := 0; i < 300; i++ {
		lines = append(lines, "第"+strconv.Itoa(i)+"行要求：这一行的长度足够把简报推到 10 KiB 上限之外。")
	}
	def := &spec.Task{ID: "T1", Title: "执行", Grant: "role:a",
		Prompt: strings.Join(lines, "\n"),
		Reads:  []spec.AssetRef{{Asset: "brief-x.md"}, {Asset: "baseline-x.md"}},
		Writes: []spec.AssetRef{{Asset: "out.md"}},
		Intent: spec.Intent{Text: "按两份输入写 out.md"},
	}
	wf := &store.Workflow{ID: "wf", BUID: "bu", WorkflowID: "flow",
		AssetBindings: map[string]spec.AssetBinding{
			"baseline-x.md": {Read: &spec.Locator{Type: "artifact", Artifact: &spec.ArtifactRef{ID: "a1"}}},
		}}
	out := renderTaskBrief(wf, &store.Task{ID: "wf:T1"}, def, spec.Workflow{}, map[string]string{"upstream": "要点"}, "")

	if len(out) > briefMaxBytes {
		t.Fatalf("brief is %d bytes, want <= %d", len(out), briefMaxBytes)
	}
	// T3 reproduced this exact shape: a long prompt pushed "固定输入" out with
	// neither heading nor marker, so the agent never learned what to read.
	for _, want := range []string{"固定输入：", "（已省略 2 行）", "完成条件：按两份输入写 out.md", "要写：out.md（先 asset_put，再 task_submit）"} {
		if !strings.Contains(out, want) {
			t.Fatalf("AC-6 violated: brief is missing %q\n--- brief ---\n%s", want, out)
		}
	}
}

// A cut prompt loses whole lines; a half Chinese sentence is worse than a short
// one, so the assembler reports how many lines it left out.
func TestBrief_CutsThePromptByLines(t *testing.T) {
	var lines []string
	for i := 0; i < 300; i++ {
		lines = append(lines, "第"+strconv.Itoa(i)+"条：每一条都是一整行完整的要求，任何一条被切一半都会读不通。")
	}
	def := &spec.Task{ID: "D1", Title: "设计", Grant: "role:a",
		Prompt: strings.Join(lines, "\n"),
		Writes: []spec.AssetRef{{Asset: "architecture"}},
		Intent: spec.Intent{Text: "architecture 有修订"},
	}
	out := renderTaskBrief(&store.Workflow{ID: "wf", BUID: "bu", WorkflowID: "flow"}, &store.Task{ID: "wf:D1"}, def, spec.Workflow{}, nil, "")

	i := strings.Index(out, "（已省略 ")
	if i < 0 {
		t.Fatalf("no omission marker:\n%s", out)
	}
	marker := out[i:]
	body := out[:i]
	kept := 0
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "第") {
			kept++
			if !strings.HasSuffix(strings.TrimSpace(line), "。") {
				t.Fatalf("kept a half line: %q", line)
			}
		}
	}
	var dropped int
	if _, err := fmt.Sscanf(marker, "（已省略 %d 行）", &dropped); err != nil {
		t.Fatalf("marker is not a count: %q", marker)
	}
	if kept+dropped != len(lines) {
		t.Fatalf("kept %d + omitted %d != %d lines", kept, dropped, len(lines))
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
