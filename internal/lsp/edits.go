package lsp

import (
	"sort"
	"strings"
	"unicode/utf16"
)

// ApplyTextEdits applies LSP TextEdits to content in reverse document order
// using UTF-16 code-unit columns per the LSP specification.
func ApplyTextEdits(content string, edits []TextEdit) string {
	if len(edits) == 0 {
		return content
	}

	lineStarts := computeLineStarts(content)
	type byteEdit struct {
		start int
		end   int
		text  string
		idx   int
	}
	resolved := make([]byteEdit, 0, len(edits))
	for i, e := range edits {
		s := positionToByteOffset(content, lineStarts, e.Range.Start)
		end := positionToByteOffset(content, lineStarts, e.Range.End)
		if end < s {
			end = s
		}
		resolved = append(resolved, byteEdit{start: s, end: end, text: e.NewText, idx: i})
	}

	// Sort descending by start, then end, then original index descending so
	// earlier byte offsets remain valid while splicing from back to front.
	sort.Slice(resolved, func(i, j int) bool {
		if resolved[i].start != resolved[j].start {
			return resolved[i].start > resolved[j].start
		}
		if resolved[i].end != resolved[j].end {
			return resolved[i].end > resolved[j].end
		}
		return resolved[i].idx > resolved[j].idx
	})

	buf := []byte(content)
	lastStart := len(buf) + 1
	for _, e := range resolved {
		// Skip overlapping edits defensively.
		if e.end > lastStart {
			continue
		}
		next := make([]byte, 0, len(buf)-(e.end-e.start)+len(e.text))
		next = append(next, buf[:e.start]...)
		next = append(next, e.text...)
		next = append(next, buf[e.end:]...)
		buf = next
		lastStart = e.start
	}
	return string(buf)
}

func computeLineStarts(content string) []int {
	starts := []int{0}
	for i := 0; i < len(content); i++ {
		if content[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

func positionToByteOffset(content string, lineStarts []int, pos Position) int {
	if pos.Line < 0 {
		return 0
	}
	if pos.Line >= len(lineStarts) {
		return len(content)
	}
	lineStart := lineStarts[pos.Line]
	lineEnd := len(content)
	if pos.Line+1 < len(lineStarts) {
		lineEnd = lineStarts[pos.Line+1] - 1
	}
	// Strip trailing \r so character offsets stay inside the line content.
	if lineEnd > lineStart && content[lineEnd-1] == '\r' {
		lineEnd--
	}
	if pos.Character <= 0 {
		return lineStart
	}

	line := content[lineStart:lineEnd]
	units := 0
	byteIdx := 0
	for byteIdx < len(line) && units < pos.Character {
		r := rune(0)
		var size int
		for i, ch := range line[byteIdx:] {
			r = ch
			if i == 0 {
				size = len(string(ch))
				break
			}
		}
		if size == 0 {
			break
		}
		units += len(utf16.Encode([]rune{r}))
		byteIdx += size
	}
	if strings.HasPrefix(content[lineStart+byteIdx:], "\r\n") && units < pos.Character {
		return lineStart + byteIdx
	}
	return lineStart + byteIdx
}
