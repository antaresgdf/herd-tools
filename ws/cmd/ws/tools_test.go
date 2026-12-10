package main

import (
	"encoding/json"
	"reflect"
	"testing"

	"herdr-tools/ws/internal/version"
)

func TestCLIVersion(t *testing.T) {
	code, out, errs := ws(t, "version", "-json")
	if code != 0 {
		t.Fatalf("version: %d %q", code, errs)
	}
	var info version.Info
	if err := json.Unmarshal([]byte(out), &info); err != nil || info != version.Get() {
		t.Fatalf("version json %q: %v", out, err)
	}
	if code, _, _ := ws(t, "version", "extra"); code != 2 {
		t.Fatalf("version with an argument: exit %d, want 2", code)
	}
}

func TestCLITrashNeedsAPath(t *testing.T) {
	if code, _, _ := ws(t, "trash"); code != 2 {
		t.Fatalf("trash without a path: exit %d, want 2", code)
	}
}

func TestAbsPaths(t *testing.T) {
	got, err := absPaths("/w/p", []string{"a/../b.txt", "/x/y"})
	if err != nil || !reflect.DeepEqual(got, []string{"/w/p/b.txt", "/x/y"}) {
		t.Fatalf("absPaths: %v %v", got, err)
	}
	if _, err := absPaths("/w", []string{""}); err == nil {
		t.Fatal("an empty path must be refused")
	}
}
