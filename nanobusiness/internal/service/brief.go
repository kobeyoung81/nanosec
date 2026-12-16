package service

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// briefMaxBytes keeps one task message readable without letting it push the
// instructions out of the way. Sections are assembled, not sliced: a byte cut
// through the middle of "要写" is worse than a shorter brief.
const briefMaxBytes = 10 << 10

// redispatchNoteMaxBytes is the whole note; it carries no section of the brief.
const redispatchNoteMaxBytes = 1 << 10

// briefSection is one block of the brief. Sections are decided by meaning, not
// by size: the ones an agent cannot do the job without are Mandatory, and the
// prompt is Soft because it is the only part that can legitimately be long.
type briefSection struct {
	Title     string // "" prints the lines without a heading
	Lines     []string
	Mandatory bool // never dropped for space
	Soft      bool // when it does not fit, cut whole lines and say how many were left out
}

// renderTaskBrief is the paragraph the agent reads. It names the task id and says
// that task_submit is the only way to finish, because a model that answers "done"
// in prose leaves the task untouched.
func renderTaskBrief(wf *store.Workflow, task *store.Task, def *spec.Task, wfSpec spec.Workflow, upstream map[string]string, manual string) string {
	_ = wfSpec
	return assembleBrief(briefSections(wf, task, def, upstream, manual), briefMaxBytes)
}

// briefSections is the brief's content before it is fitted to a size.
func briefSections(wf *store.Workflow, task *store.Task, def *spec.Task, upstream map[string]string, manual string) []briefSection {
	title := def.Title
	if title == "" {
		title = def.ID
	}
	sections := []briefSection{{
		Lines:     []string{fmt.Sprintf("【业务单元任务】%s · %s · %s %s", wf.BUID, wf.WorkflowID, def.ID, title)},
		Mandatory: true,
	}, {
		Lines:     []string{"任务已派给你（task_id=" + task.ID + "）。先调用 task_ack 确认接手，再开始；完成后用 task_submit 提交。"},
		Mandatory: true,
	}}
	if len(def.Reads) > 0 {
		var names []string
		for _, r := range def.Reads {
			names = append(names, r.Asset)
		}
		sections = append(sections, briefSection{Lines: []string{"要读：" + strings.Join(names, "、")}, Mandatory: true})
	}
	if len(def.Writes) > 0 {
		var names []string
		for _, w := range def.Writes {
			names = append(names, w.Asset)
		}
		sections = append(sections, briefSection{Lines: []string{"要写：" + strings.Join(names, "、") + "（先 asset_put，再 task_submit）"}, Mandatory: true})
	}
	// What this task is for, in the definition's own words. An empty prompt is
	// the difference between "do the task" and "do it the way this project
	// expects", which is exactly what a new agent has no way to know.
	if p := strings.TrimSpace(def.Prompt); p != "" {
		sections = append(sections, briefSection{Title: "本任务要求", Lines: strings.Split(p, "\n"), Mandatory: true, Soft: true})
	}

	// How this role does the job. Soft, not Mandatory: a long manual may be
	// trimmed by whole lines with an "已省略 n 行" marker, and it never eats the
	// space the mandatory sections after it need.
	if m := strings.TrimSpace(manual); m != "" {
		sections = append(sections, briefSection{Title: "角色手册", Lines: strings.Split(m, "\n"), Soft: true})
	}

	// What each upstream delivery says to its consumer. Without this the agent
	// has to read every input in full just to find the two lines that matter.
	if len(upstream) > 0 {
		ids := make([]string, 0, len(upstream))
		for id := range upstream {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		lines := make([]string, 0, len(ids))
		for _, id := range ids {
			lines = append(lines, fmt.Sprintf("- %s：%s", id, upstream[id]))
		}
		sections = append(sections, briefSection{Title: "上游要点", Lines: lines})
	}

	// Fixed inputs are the assets this task was told to read. Listing the address
	// (not the asset's name) is what makes this work for any domain pack; an
	// asset the run produces itself has no address yet and says so.
	if lines := fixedInputLines(wf, def); len(lines) > 0 {
		sections = append(sections, briefSection{Title: "固定输入", Lines: lines})
	}

	sections = append(sections, briefSection{
		Lines:     []string{"完成任务的唯一方式是调用 task_submit；只回复一句话不会改变任务状态。"},
		Mandatory: true,
	})
	return sections
}

// fixedInputLines reads the task's own reads, not the unit's binding keys: a big
// unit binds a dozen assets and only a few of them are this task's inputs.
func fixedInputLines(wf *store.Workflow, def *spec.Task) []string {
	var lines []string
	for _, ref := range def.Reads {
		if b, ok := wf.AssetBindings[ref.Asset]; ok && b.Read != nil {
			lines = append(lines, fmt.Sprintf("- %s：%s（开工前先看）", ref.Asset, describeLocator(*b.Read)))
			continue
		}
		lines = append(lines, fmt.Sprintf("- %s：本流程内产出（先 asset_get）", ref.Asset))
	}
	return lines
}

// assembleBrief fits the sections into maxBytes. Mandatory sections are written
// whole even when that takes the output over the ceiling: a brief without "要写"
// is worse than a long one, and silently dropping it is worse than both. A soft
// section is fitted into what the sections after it cannot live without, so the
// ordinary long brief still ends below the cap.
func assembleBrief(sections []briefSection, maxBytes int) string {
	var b strings.Builder
	for i, sec := range sections {
		head := sectionHead(sec)
		prefix := ""
		if b.Len() > 0 {
			prefix = "\n"
		}
		block := renderSection(prefix, head, sec.Lines)
		// Room for the sections that follow and cannot be cut; a section that
		// fits only by eating their space does not fit.
		ceiling := maxBytes - reservedFor(sections[i+1:])
		if b.Len()+len(block) <= ceiling {
			b.WriteString(block)
			continue
		}
		if sec.Soft {
			limit := ceiling
			var kept []string
			for _, line := range sec.Lines {
				candidate := append(append([]string{}, kept...), line)
				text := renderSection(prefix, head, candidate) + "\n" + omissionMarker(len(sec.Lines)-len(candidate))
				if b.Len()+len(text) > limit {
					break
				}
				kept = candidate
			}
			b.WriteString(renderSection(prefix, head, kept))
			b.WriteString("\n" + omissionMarker(len(sec.Lines)-len(kept)))
			continue
		}
		if !sec.Mandatory {
			// A section that does not fit is never dropped without a trace: the
			// heading and the count say what is missing. Dropping it silently is
			// how "固定输入" once vanished from a brief whose prompt was long.
			b.WriteString(prefix + head + "\n" + omissionMarker(len(sec.Lines)))
			continue
		}
		b.WriteString(block)
	}
	return b.String()
}

// reservedFor is the space the sections after this one cannot live without: the
// mandatory ones are written whole, and a droppable one still keeps its heading
// and its omission marker. A soft section is fitted into what is left rather
// than into the whole ceiling.
func reservedFor(rest []briefSection) int {
	n := 0
	for _, sec := range rest {
		switch {
		case sec.Mandatory && !sec.Soft:
			n += len(renderSection("\n", sectionHead(sec), sec.Lines))
		case !sec.Mandatory:
			// A droppable section still keeps its heading and its omission marker,
			// so that much space is reserved for it as well.
			n += 1 + len(sectionHead(sec)) + 1 + len(omissionMarker(len(sec.Lines)))
		}
	}
	return n
}

func sectionHead(sec briefSection) string {
	if sec.Title == "" {
		return ""
	}
	return sec.Title + "："
}

// renderSection prints one section. A titled section puts the heading on its own
// line; the untitled first section is a plain line.
func renderSection(prefix, head string, lines []string) string {
	if head == "" {
		return prefix + strings.Join(lines, "\n")
	}
	if len(lines) == 0 {
		return prefix + head
	}
	return prefix + head + "\n" + strings.Join(lines, "\n")
}

func omissionMarker(dropped int) string {
	return fmt.Sprintf("（已省略 %d 行）", dropped)
}

// renderResumeNote is the continue message a stalled task gets: the session
// already holds the first brief and the work so far, so this only says the task
// is still yours and asks for the finish.
func renderResumeNote(wf *store.Workflow, task *store.Task, def *spec.Task, attempt int) string {
	title := def.Title
	if title == "" {
		title = def.ID
	}
	remaining := redispatchMax - (attempt - 1)
	last := "还可续派 " + fmt.Sprint(remaining) + " 次，用完请改派或结束流程。"
	if remaining <= 0 {
		last = "这是最后一次续派，再停摆请改派或结束流程。"
	}
	out := fmt.Sprintf("【业务单元任务】%s · %s · %s %s\n", wf.BUID, wf.WorkflowID, def.ID, title) +
		fmt.Sprintf("任务仍在进行中（task_id=%s，第 %d 次续派），无需 task_ack。上一轮回复中断，首份简报在本会话开头，要读 / 要写 / 完成条件不变；请接着完成并用 asset_put 写资产、task_submit 提交。\n", task.ID, attempt) +
		last
	if len(out) > redispatchNoteMaxBytes {
		cut := redispatchNoteMaxBytes
		for cut > 0 && !utf8.RuneStart(out[cut]) {
			cut--
		}
		out = out[:cut] + "…"
	}
	return out
}

// renderRedispatchNote is the whole message a person sends again: the first
// brief stays at the top of the session, so this only says what changed.
func renderRedispatchNote(wf *store.Workflow, task *store.Task, def *spec.Task, attempt int) string {
	title := def.Title
	if title == "" {
		title = def.ID
	}
	remaining := redispatchMax - (attempt - 1)
	last := "先 task_ack 接手；还可重派 " + fmt.Sprint(remaining) + " 次，用完转人工处置。"
	if remaining <= 0 {
		last = "这是最后一次派发，超时会停在待人工。"
	}
	out := fmt.Sprintf("【业务单元任务】%s · %s · %s %s\n", wf.BUID, wf.WorkflowID, def.ID, title) +
		fmt.Sprintf("任务已重新派给你（task_id=%s，第 %d 次派发）。首份简报在本会话开头，要读 / 要写 / 完成条件不变。\n", task.ID, attempt) +
		last
	if len(out) > redispatchNoteMaxBytes {
		cut := redispatchNoteMaxBytes
		for cut > 0 && !utf8.RuneStart(out[cut]) {
			cut--
		}
		out = out[:cut] + "…"
	}
	return out
}
