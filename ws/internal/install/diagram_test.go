package install

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// diagramRelease installs a release whose packages are the Node runtime and a
// standalone merman whose merman-cli is script, and returns its paths.
func diagramRelease(t *testing.T, script string) Paths {
	t.Helper()
	p := testPaths(t)
	dist := t.TempDir()
	rel := release(t, "1.0.0", false)
	nodeSum := tarGz(t, filepath.Join(dist, "node.tar.gz"), map[string]string{"bin/node": "#!/bin/sh\n"})
	mermanSum := tarGz(t, filepath.Join(dist, "merman.tar.gz"), map[string]string{"merman-cli": script})
	var r Release
	_ = json.Unmarshal([]byte(read(t, filepath.Join(rel, "release.json"))), &r)
	r.LSP.Packages = map[string]Package{
		"node":   {ID: "node-1", File: "node.tar.gz", SHA256: nodeSum},
		"merman": {ID: "merman-1", File: "merman.tar.gz", SHA256: mermanSum, Standalone: true},
	}
	data, _ := json.Marshal(r)
	write(t, filepath.Join(rel, "release.json"), string(data), 0o644)
	o := opts(p, rel)
	o.Source = dist
	if err := Install(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAStandalonePackageInstallsWithoutTheNodeRuntime(t *testing.T) {
	p := diagramRelease(t, "#!/bin/sh\n")
	if err := InstallPackages(context.Background(), p, []string{"merman"}, "", io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(p.LSP(), "merman-1", "merman-cli")); err != nil {
		t.Fatal("merman must be installed")
	}
	if _, err := os.Stat(filepath.Join(p.LSP(), "node-1")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the Node runtime must not come with a standalone package: %v", err)
	}
}

func TestADiagramRendersThroughTheRendererWithTheSourceOnStdin(t *testing.T) {
	// The fake renderer prints an SVG tag, its arguments, then the source it read.
	p := diagramRelease(t, "#!/bin/sh\necho '<svg>'\necho \"$@\"\ncat\n")
	if err := InstallPackages(context.Background(), p, []string{"merman"}, "", io.Discard); err != nil {
		t.Fatal(err)
	}
	svg, err := RenderDiagram(context.Background(), p, "flowchart LR\n  A-->B\n", "dark", ForHerdr, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	want := "<svg>\n" + strings.Join(diagramArgs("dark", ForHerdr), " ") + "\nflowchart LR\n  A-->B\n"
	if string(svg) != want {
		t.Fatalf("svg = %q, want %q", svg, want)
	}
	for _, arg := range []string{"--svg-outlines", "--appearance dark", "--background transparent", "--output -"} {
		if !strings.Contains(want, arg) {
			t.Fatalf("the renderer must get %s", arg)
		}
	}
}

func TestOutputWithoutAnSVGIsAnErrorAndABrowserGetsAPage(t *testing.T) {
	empty := diagramRelease(t, "#!/bin/sh\ncat >/dev/null\n")
	if err := InstallPackages(context.Background(), empty, []string{"merman"}, "", io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := RenderDiagram(context.Background(), empty, "graph TD", "dark", ForHerdr, io.Discard); err == nil || !strings.Contains(err.Error(), "no SVG") {
		t.Fatalf("empty output must be refused: %v", err)
	}
	svg := diagramRelease(t, "#!/bin/sh\ncat >/dev/null\necho '<svg><text>Клиент</text></svg>'\n")
	if err := InstallPackages(context.Background(), svg, []string{"merman"}, "", io.Discard); err != nil {
		t.Fatal(err)
	}
	page, err := RenderDiagram(context.Background(), svg, "graph TD", "dark", ForBrowser, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<!doctype html>", `<meta charset="utf-8">`, "background:#0f172a", "<svg><text>Клиент</text></svg>"} {
		if !strings.Contains(string(page), want) {
			t.Fatalf("the page lacks %s: %s", want, page)
		}
	}
}

func TestADiagramForABrowserKeepsItsTextAndBackground(t *testing.T) {
	args := strings.Join(diagramArgs("light", ForBrowser), " ")
	for _, arg := range []string{"--svg-outlines", "--background", "resvg-safe"} {
		if strings.Contains(args, arg) {
			t.Fatalf("a browser's SVG must not get %s: %s", arg, args)
		}
	}
	if !strings.Contains(args, "--appearance light") {
		t.Fatalf("args = %s", args)
	}
}

func TestADiagramIsWrittenWholeAtAnAbsolutePathWhateverItsSize(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cache", "k.svg")
	big := []byte("<svg>" + strings.Repeat("x", 2<<20) + "</svg>") // over Herdr's 1 MiB writeTextFile limit
	if err := WriteDiagram(path, big); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != string(big) {
		t.Fatalf("wrote %d bytes, want %d", len(got), len(big))
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("no temporary file may stay: %v", entries)
	}
	if err := WriteDiagram("cache/k.svg", big); err == nil {
		t.Fatal("a relative path must be refused")
	}
}

func TestADiagramTheRendererRefusesFailsWithItsExitCodeAndMessage(t *testing.T) {
	p := diagramRelease(t, "#!/bin/sh\necho 'Diagram parse error' >&2\nexit 1\n")
	if err := InstallPackages(context.Background(), p, []string{"merman"}, "", io.Discard); err != nil {
		t.Fatal(err)
	}
	var stderr strings.Builder
	_, err := RenderDiagram(context.Background(), p, "flowchart LR\n A-->\n", "light", ForHerdr, &stderr)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("err = %v", err)
	}
	if strings.TrimSpace(stderr.String()) != "Diagram parse error" {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestADiagramNeedsTheRendererAValidAppearanceAndABoundedSource(t *testing.T) {
	p := diagramRelease(t, "#!/bin/sh\n")
	render := func(source, appearance string) error {
		_, err := RenderDiagram(context.Background(), p, source, appearance, ForHerdr, io.Discard)
		return err
	}
	if err := render("flowchart LR", "dark"); !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("a missing renderer must be ErrNotInstalled: %v", err)
	}
	if err := render("flowchart LR", "sepia"); err == nil || !strings.Contains(err.Error(), "appearance") {
		t.Fatalf("an unknown appearance must be refused: %v", err)
	}
	if err := render(strings.Repeat("x", MaxDiagramSource+1), "dark"); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Fatalf("a source over the bound must be refused: %v", err)
	}
}

func TestARasterSVGKeepsItsTextAndATransparentBackground(t *testing.T) {
	args := strings.Join(diagramArgs("dark", ForRaster), " ")
	if strings.Contains(args, "--svg-outlines") || !strings.Contains(args, "resvg-safe") || !strings.Contains(args, "--background transparent") {
		t.Fatalf("args = %s", args)
	}
}

func TestViewBoxIsReadAndARegionIsCroppedAtItsPixels(t *testing.T) {
	svg := []byte(`<?xml version="1.0"?><svg id="m" width="100%" height="7685" viewBox="-50.625 -21 2480.75 7685" style="max-width:2480px"><g/></svg>`)
	box, err := viewBox(svg)
	if err != nil || box != (Box{-50.625, -21, 2480.75, 7685}) {
		t.Fatalf("viewBox = %+v %v", box, err)
	}
	cropped := string(cropSVG(svg, Box{600, 1200, 800, 450}, 1600, 900))
	root := svgRoot.FindString(cropped)
	for _, want := range []string{`viewBox="600 1200 800 450"`, `width="1600"`, `height="900"`, `id="m"`, `style="max-width:2480px"`} {
		if !strings.Contains(root, want) {
			t.Fatalf("root %s lacks %s", root, want)
		}
	}
	if strings.Count(root, "viewBox") != 1 || strings.Count(root, "width=") != 1 || strings.Contains(root, "100%") {
		t.Fatalf("the old size stays: %s", root)
	}
	if !strings.HasPrefix(cropped, `<?xml version="1.0"?>`) || !strings.HasSuffix(cropped, "<g/></svg>") {
		t.Fatalf("only the root changes: %s", cropped)
	}
	if _, err := viewBox([]byte(`<svg width="1"><g/></svg>`)); err == nil {
		t.Fatal("an SVG without a viewBox must be refused")
	}
}

func TestARegionsPixelsAreAskedOrKeepItsProportionsWithinTheLimit(t *testing.T) {
	box := Box{0, 0, 2000, 500}
	if w, h, err := (Region{Max: 1000}).pixels(box); err != nil || w != 1000 || h != 250 {
		t.Fatalf("max: %d %d %v", w, h, err)
	}
	if w, h, err := (Region{Width: 1600, Height: 900}).pixels(box); err != nil || w != 1600 || h != 900 {
		t.Fatalf("px: %d %d %v", w, h, err)
	}
	for _, r := range []Region{{Width: MaxRasterSide + 1, Height: 10}, {Width: 0, Height: 10}, {Max: MaxRasterSide + 1}} {
		if _, _, err := r.pixels(box); err == nil {
			t.Fatalf("%+v must be refused", r)
		}
	}
	if _, _, err := (Region{Max: 100}).pixels(Box{0, 0, 0, 10}); err == nil {
		t.Fatal("an empty region must be refused")
	}
}

func TestARegionIsRenderedFromTheTextSVGToAPNG(t *testing.T) {
	// The fake renderer: Mermaid in, a raster SVG out; an SVG in (--input-kind), the PNG header and its root out.
	script := "#!/bin/sh\ncase \"$*\" in *--input-kind*) printf '\\211PNG'; grep -o '<svg[^>]*>' ;; *) cat >/dev/null; echo '<svg width=\"100%\" viewBox=\"0 0 400 200\"><text>A</text></svg>' ;; esac\n"
	p := diagramRelease(t, script)
	if err := InstallPackages(context.Background(), p, []string{"merman"}, "", io.Discard); err != nil {
		t.Fatal(err)
	}
	png, whole, err := RenderRegion(context.Background(), p, "graph TD", "dark", Region{Box: Box{100, 50, 200, 100}, Width: 800, Height: 400}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if whole != (Box{0, 0, 400, 200}) {
		t.Fatalf("whole = %+v", whole)
	}
	if !strings.HasPrefix(string(png), "\x89PNG") || !strings.Contains(string(png), `viewBox="100 50 200 100" width="800" height="400"`) {
		t.Fatalf("png = %q", png)
	}
	all, _, err := RenderRegion(context.Background(), p, "graph TD", "dark", Region{Max: 1000}, io.Discard)
	if err != nil || !strings.Contains(string(all), `viewBox="0 0 400 200" width="1000" height="500"`) {
		t.Fatalf("a zero box is the whole diagram: %q %v", all, err)
	}
}
