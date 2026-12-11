// Command herdr-tools installs, checks and removes a herdr-tools release, and
// runs the code mod's language-server daemon, its on-demand packages and its
// diagram renderer.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"herdr-tools/ws/internal/install"
	"herdr-tools/ws/internal/version"
)

const usage = `usage: herdr-tools <command> [flags]

commands:
  install -from DIR [-source DIST|URL]
                        install the release in DIR (the mods' install script runs this)
  install -on MACHINE   install the release in use on a machine of hc machine ls
  doctor [-json]        check the installed release
  uninstall             remove what herdr-tools installed
  lsp ensure|stop|status
                        the language-server daemon of the code mod
  lsp install NAME...   install packages (a language server brings the Node runtime)
  lsp ls                list the packages
  diagram [-appearance light|dark] [-browser] [-out FILE] [--] SOURCE
                        render a Mermaid diagram to SVG (package merman): on stdout,
                        or written whole to FILE; -browser: an HTML page, text as text
  diagram -png [-region X,Y,W,H] (-px WxH | -max N) -out FILE [--] SOURCE
                        a sharp PNG of the diagram or a part of it; prints its viewBox
  version               the build and the API it offers the mods (JSON)

Exit codes: 0 done, 1 failed, 2 usage, 3 a package is not installed.
`

var errUsage = errors.New("usage")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

type cli struct {
	ctx            context.Context
	stdout, stderr io.Writer
	paths          install.Paths
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		_, _ = fmt.Fprint(stderr, usage)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	paths, err := install.DefaultPaths()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "herdr-tools:", err)
		return 1
	}
	c := &cli{ctx: ctx, stdout: stdout, stderr: stderr, paths: paths}
	var cmdErr error
	switch args[0] {
	case "install":
		cmdErr = c.install(args[1:])
	case "doctor":
		cmdErr = c.doctor(args[1:])
	case "uninstall":
		cmdErr = c.uninstall(args[1:])
	case "lsp":
		cmdErr = c.lsp(args[1:])
	case "diagram":
		cmdErr = c.diagram(args[1:])
	case "version":
		cmdErr = json.NewEncoder(stdout).Encode(version.Get())
	default:
		_, _ = fmt.Fprintf(stderr, "herdr-tools: unknown command %q\n\n%s", args[0], usage)
		return 2
	}
	var exit *exitError
	switch {
	case cmdErr == nil:
		return 0
	case errors.Is(cmdErr, flag.ErrHelp):
		return 0
	case errors.Is(cmdErr, errUsage):
		return 2
	case errors.As(cmdErr, &exit):
		return exit.code // the daemon's CLI already said why
	case errors.Is(cmdErr, install.ErrNotInstalled):
		_, _ = fmt.Fprintln(stderr, "herdr-tools:", cmdErr)
		return install.NotInstalledCode
	default:
		_, _ = fmt.Fprintln(stderr, "herdr-tools:", cmdErr)
		return 1
	}
}

// exitError passes on the exit code of a program herdr-tools ran.
type exitError struct{ code int }

func (e *exitError) Error() string { return fmt.Sprintf("exit status %d", e.code) }

func (c *cli) flags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet("herdr-tools "+name, flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	return fs
}

func (c *cli) parse(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return flag.ErrHelp
		}
		return errUsage
	}
	return nil
}

func (c *cli) usageError(msg string) error {
	_, _ = fmt.Fprintf(c.stderr, "herdr-tools: %s\n", msg)
	return errUsage
}

func (c *cli) install(args []string) error {
	fs := c.flags("install")
	from := fs.String("from", "", "the release folder to install")
	source := fs.String("source", "", "the dist folder or URL it came from (LSP packages and other machines' archives come from it)")
	on := fs.String("on", "", "install the release in use on this machine (hc machine ls)")
	if err := c.parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return c.usageError("install takes flags only")
	}
	if *on != "" {
		if *from != "" || *source != "" {
			return c.usageError("-on takes no other flags: it installs the release in use, from where it came")
		}
		st, err := install.ReadState(c.paths)
		if err != nil {
			return err
		}
		return install.InstallOn(c.ctx, install.HC, *on, c.paths, st, c.stdout)
	}
	if *from == "" {
		return c.usageError("name the release folder with -from")
	}
	src := *source
	if src != "" && !isURL(src) {
		abs, err := filepath.Abs(src)
		if err != nil {
			return err
		}
		src = abs
	}
	return install.Install(c.ctx, install.Options{From: *from, Source: src, Paths: c.paths, Out: c.stdout})
}

func isURL(s string) bool {
	return len(s) > 8 && (s[:7] == "http://" || s[:8] == "https://")
}

func (c *cli) doctor(args []string) error {
	fs := c.flags("doctor")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := c.parse(fs, args); err != nil {
		return err
	}
	checks := install.Doctor(c.ctx, c.paths)
	if *asJSON {
		if err := json.NewEncoder(c.stdout).Encode(checks); err != nil {
			return err
		}
	} else {
		for _, ch := range checks {
			mark := "ok  "
			if !ch.OK {
				mark = "FAIL"
			}
			_, _ = fmt.Fprintf(c.stdout, "%s %-22s %s\n", mark, ch.Name, ch.Detail)
		}
	}
	if !install.Healthy(checks) {
		return errors.New("some checks failed")
	}
	return nil
}

func (c *cli) uninstall(args []string) error {
	fs := c.flags("uninstall")
	if err := c.parse(fs, args); err != nil {
		return err
	}
	return install.Uninstall(c.ctx, c.paths, c.stdout, nil)
}

func (c *cli) diagram(args []string) error {
	fs := c.flags("diagram")
	appearance := fs.String("appearance", "light", "the diagram's look: light or dark")
	browser := fs.Bool("browser", false, "an HTML page for a browser: the text stays text, on the diagram's background")
	png := fs.Bool("png", false, "a PNG of the diagram or of -region, sharp at its size; prints the diagram's viewBox as JSON")
	region := fs.String("region", "", "with -png: the part to draw, x,y,width,height in the diagram's viewBox units")
	px := fs.String("px", "", "with -png: the PNG's size, WIDTHxHEIGHT pixels")
	maxSide := fs.Int("max", 0, "with -png: the PNG's longer side in pixels, keeping the proportions")
	out := fs.String("out", "", "write to this absolute path, whole, instead of stdout (required with -png)")
	if err := c.parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return c.usageError("diagram takes the Mermaid source as its one argument")
	}
	source := fs.Arg(0)
	if !*png {
		if *region != "" || *px != "" || *maxSide != 0 {
			return c.usageError("-region, -px and -max go with -png")
		}
		form := install.ForHerdr
		if *browser {
			form = install.ForBrowser
		}
		data, err := install.RenderDiagram(c.ctx, c.paths, source, *appearance, form, c.stderr)
		if err != nil {
			return rendererExit(err)
		}
		if *out != "" {
			return install.WriteDiagram(*out, data)
		}
		_, err = c.stdout.Write(data)
		return err
	}
	if *browser || *out == "" || (*px == "") == (*maxSide == 0) {
		return c.usageError("-png needs -out and one of -px or -max, and no -browser")
	}
	r, err := parseRegion(*region, *px, *maxSide)
	if err != nil {
		return c.usageError(err.Error())
	}
	data, whole, err := install.RenderRegion(c.ctx, c.paths, source, *appearance, r, c.stderr)
	if err != nil {
		return rendererExit(err)
	}
	if err := install.WriteDiagram(*out, data); err != nil {
		return err
	}
	return json.NewEncoder(c.stdout).Encode(map[string][4]float64{"viewBox": {whole.X, whole.Y, whole.Width, whole.Height}})
}

// parseRegion reads -region (x,y,width,height; empty: the whole diagram),
// -px (WIDTHxHEIGHT) and -max.
func parseRegion(region, px string, maxSide int) (install.Region, error) {
	r := install.Region{Max: maxSide}
	if region != "" {
		f := strings.Split(region, ",")
		if len(f) != 4 {
			return r, fmt.Errorf("-region %q: x,y,width,height", region)
		}
		var n [4]float64
		for i, s := range f {
			v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
			if err != nil {
				return r, fmt.Errorf("-region %q: %v", region, err)
			}
			n[i] = v
		}
		r.Box = install.Box{X: n[0], Y: n[1], Width: n[2], Height: n[3]}
	}
	if px != "" {
		w, h, ok := strings.Cut(px, "x")
		width, err1 := strconv.Atoi(w)
		height, err2 := strconv.Atoi(h)
		if !ok || err1 != nil || err2 != nil {
			return r, fmt.Errorf("-px %q: WIDTHxHEIGHT", px)
		}
		r.Width, r.Height = width, height
	}
	return r, nil
}

// rendererExit turns a failed render into exit code 1: the renderer already
// said why on stderr, and its own codes must not read as herdr-tools' (2
// usage, 3 not installed), nor a signal's -1 as 255.
func rendererExit(err error) error {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return &exitError{code: 1}
	}
	return err
}

func (c *cli) lsp(args []string) error {
	if len(args) == 0 {
		return c.usageError("lsp needs a command: ensure, stop, status, install, ls")
	}
	switch args[0] {
	case "ensure", "stop", "status":
		if len(args) > 1 {
			return c.usageError("lsp " + args[0] + " takes no arguments")
		}
		err := install.RunDaemonCLI(c.ctx, c.paths, args[0], c.stdout, c.stderr)
		var exit interface{ ExitCode() int }
		if errors.As(err, &exit) {
			return &exitError{code: exit.ExitCode()}
		}
		return err
	case "install":
		if len(args) < 2 {
			return c.usageError("name the packages to install (herdr-tools lsp ls)")
		}
		return install.InstallPackages(c.ctx, c.paths, args[1:], c.stdout)
	case "ls":
		pkgs, err := install.ListPackages(c.paths)
		if err != nil {
			return err
		}
		return json.NewEncoder(c.stdout).Encode(pkgs)
	default:
		return c.usageError(fmt.Sprintf("unknown lsp command %q", args[0]))
	}
}
