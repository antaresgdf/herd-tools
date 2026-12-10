package patch

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func write(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestNewFile(t *testing.T) {
	p, err := NewFile(write(t, "a\nb"))
	if err != nil || !slices.Equal(p.Lines, []string{"@@ -0,0 +1,2 @@", "+a", "+b"}) || p.Truncated {
		t.Fatalf("%+v %v", p, err)
	}
	if p, err = NewFile(write(t, "")); err != nil || len(p.Lines) != 0 {
		t.Fatalf("empty: %+v %v", p, err)
	}
	if p, err = NewFile(write(t, "x\x00y")); err != nil || !p.Binary || len(p.Lines) != 0 {
		t.Fatalf("binary: %+v %v", p, err)
	}
}

func TestNewFileIsLimited(t *testing.T) {
	p, err := NewFile(write(t, strings.Repeat("l\n", MaxLines+10)))
	// The header counts every line; the patch keeps MaxLines lines in all.
	if err != nil || len(p.Lines) != MaxLines || !p.Truncated || p.Lines[0] != "@@ -0,0 +1,1510 @@" {
		t.Fatalf("long: %d lines truncated=%v header=%q err=%v", len(p.Lines), p.Truncated, p.Lines[0], err)
	}
	p, err = NewFile(write(t, strings.Repeat("ж", MaxLineBytes)+"\n"))
	if err != nil || !p.Truncated || len(p.Lines[1]) > MaxLineBytes+1 {
		t.Fatalf("wide: %d bytes truncated=%v err=%v", len(p.Lines[1]), p.Truncated, err)
	}
}
