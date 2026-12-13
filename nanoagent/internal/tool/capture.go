package tool

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"
)

const (
	// defaultCaptureFullCap bounds one call's saved full output (A-9).
	defaultCaptureFullCap = 32 << 20
	captureDirPerm        = 0o700
	captureFilePerm       = 0o600
)

// CaptureConfig describes where one command's output is kept: the directory of
// full-text files, the size of the body handed back to the model, and the size
// of the saved full text.
//
// Home and Shared bound the directory: the resolved Dir must sit inside Home and
// outside the shared workspace, or the capture degrades to body-only. `.nanosec`
// is writable by the agent, and nothing in the delete guard or the read-only
// whitelist stops `ln -s`, so a swapped directory would otherwise drop command
// output — possibly sensitive — outside the home (FR-8, NFR-4).
type CaptureConfig struct {
	Dir     string
	Home    string
	Shared  string
	BodyCap int
	FullCap int64
}

// Capture writes one command's output twice: the whole text to a file in the
// agent home (the full text a caller can read without re-running anything) and
// the prefix that goes back as the tool result body.
//
// The body is a prefix, never head+tail: the line-count identity
// (body lines + omitted lines = total lines) and the byte-for-byte join only
// hold for a single forward slice. Memory stays bounded — the body prefix and
// its one look-ahead byte — whatever the command prints.
type Capture struct {
	mu  sync.Mutex
	cfg CaptureConfig

	file *os.File
	path string

	head     []byte // at most BodyCap+1 bytes: the body prefix plus one look-ahead
	total    int64  // bytes seen, including what is not kept
	newlines int    // '\n' seen
	last     byte
	saved    int64 // bytes written to the full file
	tooLarge bool  // the full text exceeded FullCap

	finished     bool
	body         string
	inline       bool
	returned     int
	omittedLines int
	totalLines   int
	truncated    bool
}

// NewCapture starts capturing. A missing directory means "body only": the call
// still returns the prefix, it just cannot hand back a full-text path.
func NewCapture(cfg CaptureConfig) (*Capture, error) {
	if cfg.BodyCap <= 0 {
		cfg.BodyCap = 64 << 10
	}
	if cfg.FullCap <= 0 {
		cfg.FullCap = defaultCaptureFullCap
	}
	c := &Capture{cfg: cfg, head: make([]byte, 0, cfg.BodyCap+1)}
	if cfg.Dir == "" {
		return c, nil
	}
	if err := os.MkdirAll(cfg.Dir, captureDirPerm); err != nil {
		return nil, fmt.Errorf("tool output directory: %w", err)
	}
	dir, ok := captureDir(cfg)
	if !ok {
		// An unusable or redirected directory must not fail the command, and it
		// must not write outside the home either: body only, no path.
		return c, nil
	}
	name, err := captureName()
	if err != nil {
		return nil, err
	}
	// The file is opened through the resolved directory, so the check above and
	// the write below name the same place.
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, captureFilePerm)
	if err != nil {
		return nil, fmt.Errorf("tool output file: %w", err)
	}
	c.file, c.path = f, f.Name()
	return c, nil
}

// captureDir resolves the output directory and reports whether it may be
// written: inside Home when one is configured, and never inside the shared
// workspace. It runs on every capture, not once at startup, because the
// directory can be replaced between calls.
func captureDir(cfg CaptureConfig) (string, bool) {
	if cfg.Dir == "" {
		// Empty means "body only". Resolving it would land on "." and write
		// into whatever directory the process happens to run in.
		return "", false
	}
	real, err := filepath.EvalSymlinks(cfg.Dir)
	if err != nil {
		return "", false
	}
	real = filepath.Clean(real)
	if cfg.Shared != "" {
		if shared, err := filepath.EvalSymlinks(cfg.Shared); err == nil && within(real, filepath.Clean(shared)) {
			return "", false
		}
	}
	if cfg.Home != "" {
		home, err := filepath.EvalSymlinks(cfg.Home)
		if err != nil {
			return "", false
		}
		if !within(real, filepath.Clean(home)) {
			return "", false
		}
	}
	return real, true
}

// captureName is a random file name, so two concurrent calls can never write
// the same full-text file (FR-8, AC-34).
func captureName() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("tool output name: %w", err)
	}
	return hex.EncodeToString(raw[:]) + ".log", nil
}

// Path is the full-text file, or "" when this capture has none.
func (c *Capture) Path() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.path
}

// Write accepts a chunk of output. stdout and stderr share one Capture, so the
// order in the result is the order the process actually wrote (not stdout
// followed by stderr, which is what two separate buffers produced).
func (c *Capture) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := len(p)
	if n == 0 {
		return 0, nil
	}
	c.total += int64(n)
	c.newlines += bytes.Count(p, []byte{'\n'})
	c.last = p[n-1]
	if room := c.cfg.BodyCap + 1 - len(c.head); room > 0 {
		if n <= room {
			c.head = append(c.head, p...)
		} else {
			c.head = append(c.head, p[:room]...)
		}
	}
	if c.file != nil {
		if c.saved < c.cfg.FullCap {
			want := int64(n)
			if rest := c.cfg.FullCap - c.saved; want > rest {
				want = rest
			}
			if _, err := c.file.Write(p[:want]); err != nil {
				return n, err
			}
			c.saved += want
			if want < int64(n) {
				c.tooLarge = true
			}
		} else {
			// The cap was reached on an earlier chunk: every further byte is
			// one the saved file does not hold.
			c.tooLarge = true
		}
	}
	return n, nil
}

// Finish closes the full-text file and returns the body prefix, where the full
// text is, and whether anything was dropped.
func (c *Capture) Finish() (body, fullPath string, truncated, tooLarge bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.finished {
		return c.body, c.path, c.truncated, c.tooLarge
	}
	c.finished = true
	if c.file != nil {
		_ = c.file.Close()
		c.file = nil
	}
	c.totalLines = c.countLines()
	if c.total <= int64(c.cfg.BodyCap) {
		c.body = string(c.head)
		return c.body, c.path, false, false
	}
	c.truncated = true
	head := c.head
	if len(head) > c.cfg.BodyCap {
		head = head[:c.cfg.BodyCap]
	}
	if idx := bytes.LastIndexByte(head, '\n'); idx >= 0 {
		// A complete-line prefix: the identity the marker reports.
		c.body = string(head[:idx+1])
		c.omittedLines = c.totalLines - bytes.Count(head[:idx+1], []byte{'\n'})
	} else {
		// One line longer than the whole body: cut inside it, on a character
		// boundary, and say so (FR-7's exception).
		cut := captureCharBoundary(head)
		c.body = string(head[:cut])
		c.inline = true
		c.returned = cut
		c.omittedLines = 0
	}
	return c.body, c.path, true, c.tooLarge
}

// countLines is the wc -l line count: newline-terminated lines plus a final
// fragment without a newline, with no empty line counted for a trailing
// newline (A-7).
func (c *Capture) countLines() int {
	lines := c.newlines
	if c.total > 0 && c.last != '\n' {
		lines++
	}
	return lines
}

// captureCharBoundary returns the largest index in b that does not split a
// UTF-8 character: the cut lands after the last complete character.
func captureCharBoundary(b []byte) int {
	cut := len(b)
	// Walk back to the start of the last character: continuation bytes are
	// 10xxxxxx.
	for cut > 0 && b[cut-1]&0xC0 == 0x80 {
		cut--
	}
	if cut > 0 {
		// If that character does not decode on its own it is incomplete here.
		if r, size := utf8.DecodeRune(b[cut-1:]); r == utf8.RuneError && size <= 1 {
			cut--
		}
	}
	return cut
}

// SpillText saves a whole result in the capture directory and returns its path,
// or "" when the directory is unusable. It is the escape hatch for the layers
// that cut a result without running a command — the agent loop's safety net and
// the parallel renderer: both drop content, so both must be able to name where
// the whole text went (FR-7).
func SpillText(cfg CaptureConfig, data []byte) string {
	dir, ok := captureDir(cfg)
	if !ok {
		return ""
	}
	name, err := captureName()
	if err != nil {
		return ""
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, captureFilePerm); err != nil {
		return ""
	}
	return path
}

// ByteMarker is the truncation marker for content cut by byte count rather than
// by line (a merged batch, a safety net). It keeps the closed set's single
// literal and names the amount, the total and where the full text is.
func ByteMarker(omitted, total int, path string) string {
	where := path
	if where == "" {
		where = "(本次调用未保存全文)"
	}
	return fmt.Sprintf("[truncated] 已省略 %d / 总 %d 字节；全文：%s", omitted, total, where)
}

// Marker renders the truncation marker lines for a finished capture (FR-7,
// FR-8). The marker is not part of the body: a caller that joins body and full
// text must leave these lines out. It returns "" when nothing was dropped.
func (c *Capture) Marker(fullPath string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.finished || !c.truncated {
		return ""
	}
	where := fullPath
	if where == "" {
		where = "(本次调用未保存全文)"
	}
	var b strings.Builder
	if c.inline {
		fmt.Fprintf(&b, "[truncated] 行内截断；已返回 %d / 总 %d 字节（已省略 %d 字节）；全文：%s\n",
			c.returned, c.total, c.total-int64(c.returned), where)
	} else {
		fmt.Fprintf(&b, "[truncated] 已省略 %d / 总 %d 行；全文：%s\n", c.omittedLines, c.totalLines, where)
	}
	if c.tooLarge {
		fmt.Fprintf(&b, "[truncated] 已保存前 %d MiB / 全文超出保存上限；全文：%s\n", c.cfg.FullCap>>20, where)
	}
	return b.String()
}
