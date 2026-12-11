package install

import (
	"context"
	"fmt"
	"io"
	"os"
)

// Uninstall takes away what the state says herdr-tools put here: its links
// in BinDir (the CLIs, and git where it linked one), its PATH lines in the
// profile file, the data folder and the daemon's state. The mods, layout and
// keys came in through Herdr's gallery and go the same way: deleting them.
// stop stops the language-server daemon first; nil uses StopDaemon.
func Uninstall(ctx context.Context, p Paths, out io.Writer, stop func(context.Context) error) error {
	unlock, err := lock(p)
	if err != nil {
		return err
	}
	defer unlock()
	st, err := ReadState(p)
	if err != nil {
		return err
	}
	if st.Version == "" {
		return fmt.Errorf("herdr-tools is not installed in %s", p.Data)
	}
	if stop == nil {
		stop = func(ctx context.Context) error { return StopDaemon(ctx, p) }
	}
	if err := stop(ctx); err != nil {
		return fmt.Errorf("stop the language-server daemon: %w", err)
	}
	for _, link := range st.Links {
		if _, err := os.Lstat(link); err != nil {
			continue
		}
		if !p.ours(link) {
			_, _ = fmt.Fprintf(out, "kept %s (points elsewhere now)\n", link)
			continue
		}
		if err := os.Remove(link); err != nil {
			return err
		}
	}
	if st.Profile != "" {
		if err := removeProfileBlock(st.Profile); err != nil {
			return err
		}
	}
	for _, dir := range []string{p.Data, p.State} {
		if dir == "" {
			continue
		}
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
	}
	_ = os.Remove(p.lockPath()) // ours, held until this returns; flock does not need the name
	_, _ = fmt.Fprintf(out, "herdr-tools %s removed. Its mods and layout stay in Herdr: delete them there, after switching layouts (ctrl-shift-l).\n", st.Version)
	return nil
}
