package install

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// DiagramPackage is the release's package with the diagram renderer: merman's
// CLI (https://github.com/Latias94/merman), Mermaid without a browser.
const DiagramPackage = "merman"

// diagramBinary is the renderer's program at the top of its package.
const diagramBinary = "merman-cli"

// MaxDiagramSource bounds the Mermaid source of one diagram, in bytes. The
// code mod passes it as an argument, and a diagram in a document is far smaller.
const MaxDiagramSource = 100_000

// MaxRasterSide bounds a PNG's side in pixels: merman's own default limit, and
// about what Herdr draws as one image.
const MaxRasterSide = 4096

// DiagramTimeout bounds one render: a diagram the renderer cannot finish
// must not hold the Markdown preview.
const DiagramTimeout = 20 * time.Second

// Appearances are the diagram looks the code mod asks for, after Herdr's theme.
var Appearances = []string{"light", "dark"}

// Form is what RenderDiagram makes of a diagram.
type Form int

const (
	// ForHerdr is an SVG with its text as outlines, as Herdr's image loader
	// (resvg) has none of the fonts the text would name, on a transparent
	// background, so the diagram sits on the preview's own.
	ForHerdr Form = iota
	// ForBrowser is an HTML page with the SVG, its text as text to select and
	// find, on the theme's own background.
	ForBrowser
	// ForRaster is an SVG for resvg with its text as text: the renderer draws
	// it to PNG with its own fonts (RenderRegion), sharp at any size.
	ForRaster
)

// diagramArgs are the renderer's arguments for a form: Mermaid from stdin,
// SVG to stdout. A change here draws diagrams differently: raise RENDERER in
// mods/code/lib/diagrams.js with it, so the mod's cache draws anew.
func diagramArgs(appearance string, form Form) []string {
	args := []string{"render", "-", "--quiet", "--format", "svg", "--output", "-", "--theme", "studio", "--appearance", appearance}
	switch form {
	case ForHerdr:
		return append(args, "--svg-pipeline", "resvg-safe", "--svg-outlines", "--background", "transparent")
	case ForRaster:
		return append(args, "--svg-pipeline", "resvg-safe", "--background", "transparent")
	default:
		return args
	}
}

// rasterArgs draw an SVG from stdin to a PNG on stdout at the SVG's own size.
func rasterArgs() []string {
	return []string{"render", "-", "--quiet", "--input-kind", "svg", "--format", "png", "--output", "-"}
}

// renderer is the release's renderer program, or ErrNotInstalled.
func renderer(p Paths) (string, error) {
	rel, err := currentRelease(p)
	if err != nil {
		return "", err
	}
	pkg, ok := rel.LSP.Packages[DiagramPackage]
	if !ok {
		return "", fmt.Errorf("release %s has no diagram renderer", rel.Version)
	}
	if !installed(p, pkg) {
		return "", fmt.Errorf("the diagram renderer is %w: herdr-tools lsp install %s", ErrNotInstalled, DiagramPackage)
	}
	return filepath.Join(packageDir(p, pkg), diagramBinary), nil
}

// runRenderer runs the renderer with input on stdin and returns its stdout;
// its errors go to stderr. A failed run is the renderer's *exec.ExitError.
func runRenderer(ctx context.Context, program string, args []string, input []byte, stderr io.Writer) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, DiagramTimeout)
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Stdin = bytes.NewReader(input)
	cmd.Stdout, cmd.Stderr = &out, stderr
	err := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, fmt.Errorf("the diagram took longer than %s to render", DiagramTimeout)
	}
	return out.Bytes(), err
}

func checkDiagram(source, appearance string) error {
	if !contains(Appearances, appearance) {
		return fmt.Errorf("appearance %q: use %s", appearance, strings.Join(Appearances, " or "))
	}
	if len(source) > MaxDiagramSource {
		return fmt.Errorf("the diagram is %d bytes; at most %d are rendered", len(source), MaxDiagramSource)
	}
	return nil
}

// RenderDiagram returns one Mermaid diagram from the release's renderer in a
// form: an SVG, or an HTML page for a browser. The renderer's errors (a parse
// error, say) go to stderr. Output without an SVG is an error: it must not
// reach the code mod's cache. A missing renderer is ErrNotInstalled; a failed
// render is the renderer's *exec.ExitError.
func RenderDiagram(ctx context.Context, p Paths, source, appearance string, form Form, stderr io.Writer) ([]byte, error) {
	if err := checkDiagram(source, appearance); err != nil {
		return nil, err
	}
	program, err := renderer(p)
	if err != nil {
		return nil, err
	}
	svg, err := runRenderer(ctx, program, diagramArgs(appearance, form), []byte(source), stderr)
	if err != nil {
		return nil, err
	}
	if !bytes.Contains(svg, []byte("<svg")) {
		return nil, errors.New("the renderer gave no SVG")
	}
	if form == ForBrowser {
		return browserPage(svg, appearance), nil
	}
	return svg, nil
}

// Box is a rectangle in a diagram's own units: its viewBox, or a part of it.
type Box struct{ X, Y, Width, Height float64 }

// Region asks for a PNG of part of a diagram (Box; zero: all of it) at Width
// by Height pixels, or with its longer side at Max pixels.
type Region struct {
	Box           Box
	Width, Height int
	Max           int
}

// RenderRegion returns a PNG of a region of a Mermaid diagram and the
// diagram's whole viewBox, the units the region is in. The renderer draws its
// SVG with the text as text, with its own fonts, so the PNG is sharp at the
// size asked: the code mod's full-screen view draws the part on screen anew
// for each zoom instead of one huge image.
func RenderRegion(ctx context.Context, p Paths, source, appearance string, r Region, stderr io.Writer) ([]byte, Box, error) {
	// One deadline for both runs: the code mod waits for the whole of it.
	ctx, cancel := context.WithTimeout(ctx, DiagramTimeout)
	defer cancel()
	svg, err := RenderDiagram(ctx, p, source, appearance, ForRaster, stderr)
	if err != nil {
		return nil, Box{}, err
	}
	whole, err := viewBox(svg)
	if err != nil {
		return nil, Box{}, err
	}
	box := r.Box
	if box == (Box{}) {
		box = whole
	}
	width, height, err := r.pixels(box)
	if err != nil {
		return nil, Box{}, err
	}
	program, err := renderer(p)
	if err != nil {
		return nil, Box{}, err
	}
	png, err := runRenderer(ctx, program, rasterArgs(), cropSVG(svg, box, width, height), stderr)
	if err != nil {
		return nil, Box{}, err
	}
	if !bytes.HasPrefix(png, []byte("\x89PNG")) {
		return nil, Box{}, errors.New("the renderer gave no PNG")
	}
	return png, whole, nil
}

// pixels is the PNG's size for a box: as asked, or the box's proportions
// with the longer side at Max.
func (r Region) pixels(box Box) (int, int, error) {
	if box.Width <= 0 || box.Height <= 0 {
		return 0, 0, fmt.Errorf("the region %gx%g is empty", box.Width, box.Height)
	}
	width, height := r.Width, r.Height
	if r.Max > 0 {
		k := float64(r.Max) / math.Max(box.Width, box.Height)
		width, height = max(1, int(math.Round(box.Width*k))), max(1, int(math.Round(box.Height*k)))
	}
	if width < 1 || height < 1 || width > MaxRasterSide || height > MaxRasterSide {
		return 0, 0, fmt.Errorf("a PNG of %dx%d: each side must be 1 to %d pixels", width, height, MaxRasterSide)
	}
	return width, height, nil
}

var (
	svgRoot   = regexp.MustCompile(`<svg\b[^>]*>`)
	boxAttr   = regexp.MustCompile(`\s*\bviewBox\s*=\s*["'][^"']*["']`)
	boxValue  = regexp.MustCompile(`\bviewBox\s*=\s*["']([^"']*)["']`)
	sizeAttrs = regexp.MustCompile(`\s+(?:width|height)\s*=\s*["'][^"']*["']`)
)

// viewBox reads the root element's viewBox.
func viewBox(svg []byte) (Box, error) {
	m := boxValue.FindSubmatch(svgRoot.Find(svg))
	if m == nil {
		return Box{}, errors.New("the renderer's SVG has no viewBox")
	}
	f := strings.FieldsFunc(string(m[1]), func(r rune) bool { return r == ' ' || r == ',' || r == '\t' || r == '\n' })
	if len(f) != 4 {
		return Box{}, fmt.Errorf("viewBox %q", m[1])
	}
	var n [4]float64
	for i, s := range f {
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return Box{}, fmt.Errorf("viewBox %q: %w", m[1], err)
		}
		n[i] = v
	}
	if n[2] <= 0 || n[3] <= 0 {
		return Box{}, fmt.Errorf("viewBox %q is empty", m[1])
	}
	return Box{n[0], n[1], n[2], n[3]}, nil
}

// cropSVG sets the root element to show box at width by height pixels.
func cropSVG(svg []byte, box Box, width, height int) []byte {
	loc := svgRoot.FindIndex(svg)
	root := string(svg[loc[0]:loc[1]])
	root = sizeAttrs.ReplaceAllLiteralString(boxAttr.ReplaceAllLiteralString(root, ""), "")
	attrs := fmt.Sprintf(` viewBox="%g %g %g %g" width="%d" height="%d"`, box.X, box.Y, box.Width, box.Height, width, height)
	root = strings.Replace(root, "<svg", "<svg"+attrs, 1)
	out := make([]byte, 0, len(svg)+len(attrs))
	out = append(out, svg[:loc[0]]...)
	out = append(out, root...)
	return append(out, svg[loc[1]:]...)
}

// browserPage puts a browser's SVG in an HTML page: the system opens a .html
// file in the browser, while a .svg file may go to an image viewer, without
// text to select and find. The page's background is the diagram's look.
func browserPage(svg []byte, appearance string) []byte {
	background, color := "#ffffff", "#0f172a"
	if appearance == "dark" {
		background, color = "#0f172a", "#e2e8f0"
	}
	var page bytes.Buffer
	fmt.Fprintf(&page, "<!doctype html>\n<html><head><meta charset=\"utf-8\"><title>Diagram</title>"+
		"<style>body{margin:0;padding:24px;background:%s;color:%s}svg{display:block;margin:0 auto;height:auto}</style>"+
		"</head><body>\n", background, color)
	page.Write(svg)
	page.WriteString("\n</body></html>\n")
	return page.Bytes()
}

// WriteDiagram puts a rendered diagram at path whole: a reader of path (the
// code mod's cache, shared by its copies) never sees half of it. The path is absolute.
func WriteDiagram(path string, data []byte) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("%s: the output path must be absolute", path)
	}
	return writeFileAtomic(path, data, 0o644)
}
