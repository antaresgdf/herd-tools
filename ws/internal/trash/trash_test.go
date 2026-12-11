package trash

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAFileGoesToTheHomeTrashWithItsOriginAndDate(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "share", "Trash")
	src := filepath.Join(base, "work", "a b%.txt")
	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 11, 9, 30, 5, 0, time.Local)
	for i := 0; i < 2; i++ {
		if err := os.WriteFile(src, []byte{byte('0' + i)}, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := moveFreedesktop(src, home, 501, now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Lstat(src); !os.IsNotExist(err) {
		t.Fatal("the file must leave its folder")
	}
	// The second gets the next free name.
	for name, want := range map[string]string{"a b%.txt": "0", "a b%.txt.2": "1"} {
		got, err := os.ReadFile(filepath.Join(home, "files", name))
		if err != nil || string(got) != want {
			t.Fatalf("%s: %q %v", name, got, err)
		}
	}
	info, err := os.ReadFile(filepath.Join(home, "info", "a b%.txt.2.trashinfo"))
	want := "[Trash Info]\nPath=" + escapePath(src) + "\nDeletionDate=2026-12-11T09:30:05\n"
	if err != nil || string(info) != want {
		t.Fatalf("info:\n%s\nwant:\n%s", info, want)
	}
	if escapePath("/w/a b%.txt") != "/w/a%20b%25.txt" {
		t.Fatalf("escape: %s", escapePath("/w/a b%.txt"))
	}
}

func TestAFolderGoesWhole(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "Trash")
	src := filepath.Join(base, "repo")
	if err := os.MkdirAll(filepath.Join(src, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := moveFreedesktop(src, home, 501, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "files", "repo", ".git")); err != nil {
		t.Fatal(err)
	}
}

func TestTheTopTrashIsTheAdministratorsOnlyWithTheStickyBit(t *testing.T) {
	top := t.TempDir()
	if got := topTrash(top, 7); got != filepath.Join(top, ".Trash-7") {
		t.Fatalf("no .Trash: %s", got)
	}
	if err := os.Mkdir(filepath.Join(top, ".Trash"), 0o777); err != nil {
		t.Fatal(err)
	}
	if got := topTrash(top, 7); got != filepath.Join(top, ".Trash-7") {
		t.Fatalf(".Trash without the sticky bit: %s", got)
	}
	if err := os.Chmod(filepath.Join(top, ".Trash"), 0o777|os.ModeSticky); err != nil {
		t.Fatal(err)
	}
	if got := topTrash(top, 7); got != filepath.Join(top, ".Trash", "7") {
		t.Fatalf("sticky .Trash: %s", got)
	}
}
