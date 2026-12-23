package terminalinfra

import (
	"regexp"
	"strings"
)

// RingBuffer stores the most recent maxBytes of raw PTY output with monotonic
// sequence numbering so reconnecting clients and MCP bot reads get a bounded,
// accurate snapshot without unbounded memory growth.
type RingBuffer struct {
	maxBytes  int
	buf       []byte
	seq       uint64
	truncated bool
}

func NewRingBuffer(maxBytes int) *RingBuffer {
	if maxBytes <= 0 {
		maxBytes = 256 * 1024
	}
	return &RingBuffer{
		maxBytes: maxBytes,
		buf:      make([]byte, 0, min(maxBytes, 16*1024)),
	}
}

func (r *RingBuffer) Append(p []byte) uint64 {
	if len(p) == 0 {
		return r.seq
	}
	r.seq++
	if len(p) >= r.maxBytes {
		r.buf = append(r.buf[:0], p[len(p)-r.maxBytes:]...)
		r.truncated = true
		return r.seq
	}
	if len(r.buf)+len(p) > r.maxBytes {
		drop := len(r.buf) + len(p) - r.maxBytes
		copy(r.buf, r.buf[drop:])
		r.buf = r.buf[:len(r.buf)-drop]
		r.truncated = true
	}
	r.buf = append(r.buf, p...)
	return r.seq
}

func (r *RingBuffer) Snapshot() (data []byte, lastSeq uint64, truncated bool) {
	out := make([]byte, len(r.buf))
	copy(out, r.buf)
	return out, r.seq, r.truncated
}

var ansiEscapeRE = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\-_])`)

// CleanTailText strips ANSI control sequences and returns at most tailLines
// lines (and maxBytes) suitable for structured MCP tool responses.
func CleanTailText(raw []byte, tailLines int, maxBytes int) (string, bool) {
	clean := ansiEscapeRE.ReplaceAllString(string(raw), "")
	clean = strings.ReplaceAll(clean, "\r\n", "\n")
	clean = strings.ReplaceAll(clean, "\r", "")
	truncated := false
	if tailLines > 0 {
		lines := strings.Split(clean, "\n")
		if len(lines) > tailLines {
			lines = lines[len(lines)-tailLines:]
			truncated = true
		}
		clean = strings.Join(lines, "\n")
	}
	if maxBytes > 0 && len(clean) > maxBytes {
		clean = clean[len(clean)-maxBytes:]
		truncated = true
	}
	return clean, truncated
}
