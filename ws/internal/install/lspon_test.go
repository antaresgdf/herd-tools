package install

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// packagesRelease installs release 1.0.0 here with packages node and srv
// (srv runs on node), from a source without them; their archives are in the folder returned.
func packagesRelease(t *testing.T) (Paths, string, map[string]string) {
	t.Helper()
	p := testPaths(t)
	dist := t.TempDir()
	rel := release(t, "1.0.0", false)
	sums := map[string]string{
		"node.tar.gz": tarGz(t, filepath.Join(dist, "node.tar.gz"), map[string]string{"bin/node": "#!/bin/sh\n"}),
		"srv.tar.gz":  tarGz(t, filepath.Join(dist, "srv.tar.gz"), map[string]string{"srv": "x"}),
	}
	var r Release
	_ = json.Unmarshal([]byte(read(t, filepath.Join(rel, "release.json"))), &r)
	r.LSP.Packages = map[string]Package{
		"node": {ID: "node-1", File: "node.tar.gz", SHA256: sums["node.tar.gz"]},
		"srv":  {ID: "srv-2", File: "srv.tar.gz", SHA256: sums["srv.tar.gz"]},
	}
	data, _ := json.Marshal(r)
	write(t, filepath.Join(rel, "release.json"), string(data), 0o644)
	if err := Install(context.Background(), opts(p, rel)); err != nil {
		t.Fatal(err)
	}
	return p, dist, sums
}

func TestPackagesInstallFromAGivenSourceAndListWhatIsMissing(t *testing.T) {
	p, dist, sums := packagesRelease(t)
	files, err := MissingPackages(p, []string{"srv"})
	want := []PackageFile{{"node.tar.gz", sums["node.tar.gz"]}, {"srv.tar.gz", sums["srv.tar.gz"]}}
	if err != nil || !reflect.DeepEqual(files, want) {
		t.Fatalf("missing: %+v %v", files, err)
	}
	if err := InstallPackages(context.Background(), p, []string{"srv"}, "", io.Discard); err == nil || !strings.Contains(err.Error(), "has no node.tar.gz") {
		t.Fatalf("the recorded source does not hold them: %v", err)
	}
	if err := InstallPackages(context.Background(), p, []string{"srv"}, dist, io.Discard); err != nil {
		t.Fatal(err)
	}
	if files, err := MissingPackages(p, []string{"srv"}); err != nil || len(files) != 0 {
		t.Fatalf("all installed: %+v %v", files, err)
	}
	if _, err := MissingPackages(p, []string{"nope"}); err == nil {
		t.Fatal("an unknown package must be refused")
	}
}

// machinePackages answers InstallPackagesOn's herdr-tools runs on the machine:
// missing is what -missing prints; code is their exit code.
type machinePackages struct {
	missing string
	code    int
	silent  bool // fails printing nothing
	runs    [][]string
}

func (m *machinePackages) there(_ context.Context, program string, args ...string) (string, int, error) {
	if program != "hc" || len(args) < 12 || args[9] != "versions/1.0.0" {
		return "", -1, errors.New("unexpected " + strings.Join(args, " "))
	}
	tool := args[11:]
	m.runs = append(m.runs, tool)
	if m.code != 0 && m.silent {
		return "", m.code, nil
	}
	if m.code != 0 {
		return "herdr-tools: failed\n", m.code, nil
	}
	if contains(tool, "-missing") {
		return m.missing, 0, nil
	}
	return "installed srv\n", 0, nil
}

func TestInstallPackagesOnSendsTheArchivesTheMachineLacksFromAFolder(t *testing.T) {
	p, dist, sums := packagesRelease(t)
	listed, _ := json.Marshal([]PackageFile{{"node.tar.gz", sums["node.tar.gz"]}, {"srv.tar.gz", sums["srv.tar.gz"]}})
	m := &machinePackages{missing: string(listed)}
	send := &machineFake{fail: -1}
	var out bytes.Buffer
	st := State{Version: "1.0.0", Source: dist}
	if err := InstallPackagesOn(context.Background(), m.there, send.run, p, st, "vps", []string{"srv"}, &out); err != nil {
		t.Fatal(err)
	}
	dir := "/home/me/.cache/herdr-tools/uploads/1"
	wantRuns := [][]string{{"lsp", "install", "-missing", "srv"}, {"lsp", "install", "-source", dir, "srv"}}
	if !reflect.DeepEqual(m.runs, wantRuns) {
		t.Fatalf("runs there: %v", m.runs)
	}
	if !reflect.DeepEqual(send.targets, []string{dir + "/node.tar.gz", dir + "/srv.tar.gz"}) {
		t.Fatalf("each archive goes to its own name in the folder: %v", send.targets)
	}
	if send.dirs != 1 || len(send.chunks) != 2 || !reflect.DeepEqual(send.removed, []string{dir}) {
		t.Fatalf("two archives sent into a folder of their own, removed after: %+v", send)
	}
	if out.String() != "installed srv\n" {
		t.Fatalf("output: %q", out.String())
	}

	// The machine has them all: nothing is sent.
	m, send = &machinePackages{missing: "[]\n"}, &machineFake{fail: -1}
	if err := InstallPackagesOn(context.Background(), m.there, send.run, p, st, "vps", []string{"srv"}, io.Discard); err != nil || send.dirs != 0 || len(m.runs) != 1 {
		t.Fatalf("nothing missing: %+v %+v %v", m.runs, send, err)
	}
}

func TestInstallPackagesOnRefusesAnArchiveTheFolderDoesNotHold(t *testing.T) {
	p, dist, _ := packagesRelease(t)
	// The machine's platform's archive, not built here.
	listed, _ := json.Marshal([]PackageFile{{"node-linux.tar.gz", "abc"}})
	m := &machinePackages{missing: string(listed)}
	send := &machineFake{fail: -1}
	err := InstallPackagesOn(context.Background(), m.there, send.run, p, State{Version: "1.0.0", Source: dist}, "vps", []string{"srv"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "dist.mjs --all") {
		t.Fatalf("want a hint to build every platform: %v", err)
	}
	if len(send.chunks) != 0 || len(send.removed) != 1 || len(m.runs) != 1 {
		t.Fatalf("nothing installed, the folder removed: %+v %+v", m.runs, send)
	}
	for _, bad := range []string{"../etc/passwd", "..", "."} {
		listed, _ = json.Marshal([]PackageFile{{bad, "abc"}})
		m = &machinePackages{missing: string(listed)}
		if err := InstallPackagesOn(context.Background(), m.there, send.run, p, State{Version: "1.0.0", Source: dist}, "vps", []string{"srv"}, io.Discard); err == nil || !strings.Contains(err.Error(), "unexpected package file") {
			t.Fatalf("%q is not a package file: %v", bad, err)
		}
	}
	// The folder rebuilt since the machine got its release: another archive under the same name.
	listed, _ = json.Marshal([]PackageFile{{"node.tar.gz", "abc"}})
	m = &machinePackages{missing: string(listed)}
	if err := InstallPackagesOn(context.Background(), m.there, send.run, p, State{Version: "1.0.0", Source: dist}, "vps", []string{"srv"}, io.Discard); err == nil || !strings.Contains(err.Error(), "install -on vps") {
		t.Fatalf("want the hint to install the release there again: %v", err)
	}
}

func TestInstallPackagesOnLetsAMachineFetchFromAnHTTPSSource(t *testing.T) {
	p, _, _ := packagesRelease(t)
	m := &machinePackages{}
	send := &machineFake{fail: -1}
	st := State{Version: "1.0.0", Source: "https://example.com/v1.0.0"}
	if err := InstallPackagesOn(context.Background(), m.there, send.run, p, st, "vps", []string{"srv"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(m.runs, [][]string{{"lsp", "install", "-source", st.Source, "srv"}}) || send.dirs != 0 {
		t.Fatalf("the machine fetches itself: %v %+v", m.runs, send)
	}
}

func TestInstallPackagesOnSaysWhenTheReleaseIsGoneThere(t *testing.T) {
	p, dist, _ := packagesRelease(t)
	m := &machinePackages{code: releaseMissing}
	send := &machineFake{fail: -1}
	err := InstallPackagesOn(context.Background(), m.there, send.run, p, State{Version: "1.0.0", Source: dist}, "vps", []string{"srv"}, io.Discard)
	if !errors.Is(err, ErrReleaseGone) {
		t.Fatalf("want ErrReleaseGone (exit code 6, the mod installs again): %v", err)
	}
	m = &machinePackages{code: 1}
	m2 := &machinePackages{code: 1, silent: true}
	if err := InstallPackagesOn(context.Background(), m2.there, send.run, p, State{Version: "1.0.0", Source: dist}, "vps", []string{"srv"}, io.Discard); err == nil || !strings.HasSuffix(err.Error(), ": exit code 1") {
		t.Fatalf("a failure that printed nothing says its code: %v", err)
	}
	err = InstallPackagesOn(context.Background(), m.there, send.run, p, State{Version: "1.0.0", Source: dist}, "vps", []string{"srv"}, io.Discard)
	if err == nil || !strings.HasSuffix(err.Error(), ": failed") {
		t.Fatalf("the machine's error: %v", err)
	}
	if err := InstallPackagesOn(context.Background(), m.there, send.run, p, State{}, "vps", []string{"srv"}, io.Discard); err == nil {
		t.Fatal("nothing installed here: nothing to install there")
	}
}
