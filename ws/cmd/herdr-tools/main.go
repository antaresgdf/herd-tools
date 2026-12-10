// Command herdr-tools installs, checks and removes a herdr-tools release, and
// runs the code mod's language-server daemon and its on-demand packages.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"herdr-tools/ws/internal/install"
	"herdr-tools/ws/internal/version"
)

const usage = `usage: herdr-tools <command> [flags]

commands:
  install -from DIR [-source DIST|URL] [-bin-only]
                        install the release in DIR (install.sh runs this)
  install -on MACHINE [-source DIST]
                        install the CLIs on a machine of hc machine ls
  doctor [-json]        check the installed release
  uninstall             remove what herdr-tools installed
  lsp ensure|stop|status
                        the language-server daemon of the code mod
  lsp install NAME...   install LSP packages (the Node runtime comes with the first)
  lsp ls                list the LSP packages
  version               the build and the API it offers the mods (JSON)

Exit codes: 0 done, 1 failed, 2 usage, 3 an LSP package is not installed.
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
	source := fs.String("source", "", "the dist folder or URL it came from (LSP packages and machines are installed from it)")
	binOnly := fs.Bool("bin-only", false, "install the CLIs only: a machine that runs commands for a Herdr elsewhere")
	on := fs.String("on", "", "install the CLIs on this machine (hc machine ls)")
	if err := c.parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return c.usageError("install takes flags only")
	}
	if *on != "" {
		if *from != "" || *binOnly {
			return c.usageError("-on goes with -source only")
		}
		dist := *source
		st, err := install.ReadState(c.paths)
		if err != nil {
			return err
		}
		if dist == "" {
			dist = st.Source
		}
		if dist == "" || st.Version == "" {
			return errors.New("install herdr-tools here first, from a dist folder")
		}
		return install.InstallOn(c.ctx, install.HC, *on, dist, st.Version, c.stdout)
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
	return install.Install(c.ctx, install.Options{From: *from, Source: src, BinOnly: *binOnly, Paths: c.paths, Out: c.stdout})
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
	checks := install.Doctor(c.ctx, c.paths, nil)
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
