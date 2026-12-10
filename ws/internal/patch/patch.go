// Package patch reads unified diffs for display, within limits that keep a
// change readable and small enough to send and draw at once.
package patch

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"herdr-tools/ws/internal/gitx"
)

// Limits of a read patch.
const (
	MaxLines     = 1500
	MaxLineBytes = 4000
)

// Patch is the hunks of one file's change.
type Patch struct {
	// Lines is the unified diff from its first hunk header on. It is empty
	// for binary files and for changes of mode only.
	Lines []string `json:"lines"`
	// Truncated reports that lines past MaxLines were left out or a line
	// was cut to MaxLineBytes.
	Truncated bool `json:"truncated,omitempty"`
	Binary    bool `json:"binary,omitempty"`
}

// Git runs git with args in dir, which prints one file's unified diff, and
// reads it. It stops git once MaxLines lines are read.
func Git(ctx context.Context, dir string, args ...string) (Patch, error) {
	p := Patch{Lines: []string{}}
	inHunks := false
	err := gitx.Lines(ctx, dir, MaxLineBytes, func(line string, cut bool) bool {
		if !inHunks {
			if strings.HasPrefix(line, "Binary files ") {
				p.Binary = true
				return false
			}
			if inHunks = strings.HasPrefix(line, "@@"); !inHunks {
				return true // the header: diff --git, index, ---, +++
			}
		}
		if len(p.Lines) == MaxLines {
			p.Truncated = true
			return false
		}
		p.Lines = append(p.Lines, line)
		p.Truncated = p.Truncated || cut
		return true
	}, args...)
	if err != nil {
		return Patch{}, err
	}
	return p, nil
}

// NewFile reads the file at path as a patch that adds it, for a file git
// does not track yet.
func NewFile(path string) (Patch, error) {
	f, err := os.Open(path)
	if err != nil {
		return Patch{}, fmt.Errorf("read %s: %w", path, err)
	}
	defer f.Close()
	r := bufio.NewReader(f)
	head, err := r.Peek(8000)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		return Patch{}, fmt.Errorf("read %s: %w", path, err)
	}
	// git's own test: a NUL in the first 8000 bytes makes a file binary.
	if bytes.IndexByte(head, 0) >= 0 {
		return Patch{Lines: []string{}, Binary: true}, nil
	}
	p := Patch{Lines: []string{""}} // the hunk header, set once the lines are counted
	lines := 0
	for {
		line, err := r.ReadString('\n')
		if line != "" {
			lines++
			if len(p.Lines) <= MaxLines-1 {
				text := strings.TrimSuffix(line, "\n")
				if len(text) > MaxLineBytes {
					text, p.Truncated = cutRunes(text, MaxLineBytes), true
				}
				p.Lines = append(p.Lines, "+"+text)
			} else {
				p.Truncated = true
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Patch{}, fmt.Errorf("read %s: %w", path, err)
		}
	}
	if lines == 0 {
		return Patch{Lines: []string{}}, nil
	}
	p.Lines[0] = fmt.Sprintf("@@ -0,0 +1,%d @@", lines)
	return p, nil
}

// cutRunes cuts s to at most n bytes on a character boundary.
func cutRunes(s string, n int) string {
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
