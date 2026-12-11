package install

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProfileFileFollowsTheLoginShell(t *testing.T) {
	home := t.TempDir()
	cases := map[string]string{"/bin/zsh": ".zprofile", "/bin/sh": ".profile", "": ".profile", "/usr/bin/fish": ""}
	for shell, want := range cases {
		got := profileFile(shell, home)
		if want != "" {
			want = filepath.Join(home, want)
		}
		if got != want {
			t.Errorf("%q: %q, want %q", shell, got, want)
		}
	}
	// bash reads the first of its files that exists: a new one would hide .profile.
	if got := profileFile("/bin/bash", home); got != filepath.Join(home, ".profile") {
		t.Errorf("bash without files: %q", got)
	}
	write(t, filepath.Join(home, ".bash_login"), "", 0o644)
	if got := profileFile("/bin/bash", home); got != filepath.Join(home, ".bash_login") {
		t.Errorf("bash with .bash_login: %q", got)
	}
}

func TestNeedsPath(t *testing.T) {
	bin := "/h/.local/bin"
	for _, c := range []struct {
		path string
		git  bool
		want bool
	}{
		{"/usr/bin:/bin", false, true},
		{"/h/.local/bin:/usr/bin", true, false},
		{"/usr/bin:/h/.local/bin", false, false},
		{"/usr/bin:/h/.local/bin", true, true},
		{"/h/.local/bin/:/bin", true, false},
	} {
		if got := needsPath(c.path, bin, c.git); got != c.want {
			t.Errorf("%q git=%v: %v", c.path, c.git, got)
		}
	}
}

func TestABlockWithoutItsEndLineIsLeftForThePerson(t *testing.T) {
	file := filepath.Join(t.TempDir(), ".profile")
	write(t, file, profileStart+"\nexport PATH=x\n", 0o644)
	if err := removeProfileBlock(file); err == nil {
		t.Fatal("a block without its end line must not be cut")
	}
	if b, _ := os.ReadFile(file); string(b) != profileStart+"\nexport PATH=x\n" {
		t.Fatal("the file changed")
	}
}

func TestTheLoginPathIsWhatFollowsTheMarkWhateverTheProfilePrints(t *testing.T) {
	if got := afterMark("Welcome!\n\n" + pathMark + "/a:/b"); got != "/a:/b" {
		t.Fatalf("got %q", got)
	}
	if got := afterMark("nothing"); got != "" {
		t.Fatalf("got %q", got)
	}
}
