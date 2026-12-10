package install

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"herdr-tools/ws/internal/keys"
)

// Uninstall takes away what the state says herdr-tools put here: its mods and
// layouts that nobody changed, its key bindings that still hold its actions,
// its CLI links and the data folder. It works in the Herdr home it installed
// into. stop stops the language-server daemon first; nil uses StopDaemon.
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
	if st.HerdrHome != "" {
		p.HerdrHome = st.HerdrHome
	}
	var kept []string
	for _, m := range st.Mods {
		dir := filepath.Join(p.mods(), m)
		if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if ok, why := modOwned(dir); !ok {
			kept = append(kept, fmt.Sprintf("%s (%s)", dir, why))
			continue
		}
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
	}
	for l, sum := range st.Layouts {
		path := filepath.Join(p.layouts(), l)
		cur, err := fileSHA256(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || cur != sum {
			kept = append(kept, path+" (you changed it)")
			continue
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	if len(st.Keys) > 0 {
		current, err := os.ReadFile(p.keysFile())
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil {
			next, err := keys.Remove(current, st.Keys)
			if err != nil {
				return err
			}
			if string(next) != string(current) {
				if err := writeFileAtomic(p.keysFile(), next, 0o644); err != nil {
					return err
				}
			}
		}
	}
	for _, link := range st.Links {
		target, err := os.Readlink(link)
		if err != nil {
			continue
		}
		if strings.HasPrefix(target, p.Data+string(filepath.Separator)) {
			if err := os.Remove(link); err != nil {
				return err
			}
		} else {
			kept = append(kept, link+" (points elsewhere now)")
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
	for _, k := range kept {
		_, _ = fmt.Fprintf(out, "kept %s\n", k)
	}
	_, _ = fmt.Fprintf(out, "herdr-tools %s removed. If Herdr shows one of its layouts, switch layouts (ctrl-shift-l).\n", st.Version)
	return nil
}
