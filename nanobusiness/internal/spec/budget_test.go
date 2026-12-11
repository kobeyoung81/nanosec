package spec

import "testing"

// The hint is a sentence, so the ceiling may sit anywhere in it. Every spelling
// the shipped definitions use has to be recognised, and "no number" has to stay
// "nothing declared" instead of becoming a zero budget.
func TestParseSchemaBudget(t *testing.T) {
	cases := []struct {
		hint  string
		unit  string
		limit int
		ok    bool
	}{
		{"≤2KB", "bytes", 2048, true},
		{"≤ 2 KiB", "bytes", 2048, true},
		{"≤3KB，不贴长代码。", "bytes", 3072, true},
		{"模块与文件 / 每个文件一段。≤3KB，不贴长代码。", "bytes", 3072, true},
		{"≤80 行", "lines", 80, true},
		{"≤2048字节", "bytes", 2048, true},
		{"尽量短", "", 0, false},
		{"写 repo locator 或 ≤ 的文件", "", 0, false},
		{"", "", 0, false},
	}
	for _, c := range cases {
		got, ok := ParseSchemaBudget(c.hint)
		if ok != c.ok || got.Unit != c.unit || got.Limit != c.limit {
			t.Fatalf("ParseSchemaBudget(%q) = %+v,%v want %s/%d,%v", c.hint, got, ok, c.unit, c.limit, c.ok)
		}
	}

	// Both spellings in one hint: the earlier one wins, and a tie goes to bytes.
	if got, ok := ParseSchemaBudget("≤3KB，≤80 行"); !ok || got.Unit != "bytes" || got.Limit != 3072 {
		t.Fatalf("earlier match lost: %+v %v", got, ok)
	}
	if got, ok := ParseSchemaBudget("≤80 行，≤3KB"); !ok || got.Unit != "lines" || got.Limit != 80 {
		t.Fatalf("earlier match lost: %+v %v", got, ok)
	}
}

// Measure counts what a reader sees: UTF-8 bytes, and lines where the final
// newline ends the last line instead of opening an empty one.
func TestMeasure(t *testing.T) {
	cases := []struct {
		unit, content string
		want          int
	}{
		{"bytes", "中文", 6},
		{"bytes", "", 0},
		{"lines", "a\nb", 2},
		{"lines", "a\nb\n", 2},
		{"lines", "", 0},
		{"lines", "one", 1},
	}
	for _, c := range cases {
		if got := Measure(c.unit, c.content); got != c.want {
			t.Fatalf("Measure(%q,%q) = %d, want %d", c.unit, c.content, got, c.want)
		}
	}
}
