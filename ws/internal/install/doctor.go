package install

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"herdr-tools/ws/internal/agent"
)

// Check is one finding of Doctor.
type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// Doctor checks the installed release: Herdr's version, the CLIs and the API
// they offer, the mods, layouts, links and the LSP packages.
func Doctor(ctx context.Context, p Paths, herdrVersion func(context.Context) (string, error)) []Check {
	var out []Check
	add := func(name string, ok bool, format string, args ...any) {
		out = append(out, Check{Name: name, OK: ok, Detail: fmt.Sprintf(format, args...)})
	}
	st, err := ReadState(p)
	if err != nil {
		add("state", false, "%v", err)
		return out
	}
	rel, err := currentRelease(p)
	if err != nil {
		add("release", false, "%v", err)
		return out
	}
	add("release", st.Version == rel.Version, "%s in %s", rel.Version, p.Data)

	if st.HerdrHome != "" {
		if herdrVersion == nil {
			herdrVersion = HerdrAppVersion
		}
		hv, err := herdrVersion(ctx)
		switch {
		case err != nil:
			add("herdr", false, "%v", err)
		case !contains(rel.Herdr, hv):
			add("herdr", false, "Herdr %s; this release is made for %s", hv, strings.Join(rel.Herdr, ", "))
		default:
			add("herdr", true, "Herdr %s", hv)
		}
	}

	for _, cli := range []struct{ name, args string }{{"ws", "version -json"}, {"herdr-agents", "version"}} {
		bin := filepath.Join(p.Current(), "bin", cli.name)
		raw, err := exec.CommandContext(ctx, bin, strings.Fields(cli.args)...).Output()
		var info struct {
			Version string `json:"version"`
			API     int    `json:"api"`
		}
		if err == nil {
			err = json.Unmarshal(raw, &info)
		}
		switch {
		case err != nil:
			add(cli.name, false, "%s: %v", bin, err)
		case info.API != rel.API || info.Version != rel.Version:
			add(cli.name, false, "%s api %d, release %s api %d", info.Version, info.API, rel.Version, rel.API)
		default:
			add(cli.name, true, "%s api %d", info.Version, info.API)
		}
	}
	rg := filepath.Join(p.Current(), "bin", "rg")
	if raw, err := exec.CommandContext(ctx, rg, "--version").Output(); err != nil {
		add("rg", false, "%s: %v", rg, err)
	} else {
		add("rg", true, "%s", strings.SplitN(string(raw), "\n", 2)[0])
	}

	if st.HerdrHome != "" {
		p.HerdrHome = st.HerdrHome
	}
	for _, m := range st.Mods {
		dir := filepath.Join(p.mods(), m)
		mk, _ := readMarker(dir)
		owned, why := modOwned(dir)
		switch {
		case !owned:
			add("mod "+m, false, "%s %s", dir, why)
		case mk.Version != rel.Version:
			add("mod "+m, false, "%s is from %s, the release is %s: run herdr-tools install again", dir, mk.Version, rel.Version)
		default:
			add("mod "+m, true, "%s", dir)
		}
	}
	for l, sum := range st.Layouts {
		path := filepath.Join(p.layouts(), l)
		cur, err := fileSHA256(path)
		switch {
		case err != nil:
			add("layout "+l, false, "%s: %v", path, err)
		case cur != sum:
			add("layout "+l, true, "%s (changed by you; an install will refuse to replace it)", path)
		default:
			add("layout "+l, true, "%s", path)
		}
	}
	for _, link := range st.Links {
		target, err := os.Readlink(link)
		ok := err == nil && strings.HasPrefix(target, p.Data+string(filepath.Separator))
		if _, statErr := os.Stat(link); statErr != nil {
			ok = false
		}
		add("link "+filepath.Base(link), ok, "%s -> %s", link, target)
	}
	pkgs, err := ListPackages(p)
	if err != nil {
		add("lsp", false, "%v", err)
	} else {
		var have, missing []string
		for _, pk := range pkgs {
			if pk.Installed {
				have = append(have, pk.Name)
			} else {
				missing = append(missing, pk.Name)
			}
		}
		add("lsp", true, "installed: %s; on demand: %s", listOrNone(have), listOrNone(missing))
	}
	// ws starts these agents with model and effort flags and asks them for commit messages.
	for _, pr := range agent.Probes(ctx) {
		switch {
		case !pr.Installed:
			add("agent "+pr.Key, true, "not installed")
		case pr.Err != nil:
			add("agent "+pr.Key, false, "%v", pr.Err)
		case len(pr.Missing) > 0:
			add("agent "+pr.Key, false, "its help lacks %s: model, effort and commit messages may fail; update herdr-tools", strings.Join(pr.Missing, ", "))
		default:
			add("agent "+pr.Key, true, "knows the flags ws passes")
		}
	}
	return out
}

func listOrNone(list []string) string {
	if len(list) == 0 {
		return "none"
	}
	return strings.Join(list, ", ")
}

// Healthy reports whether every check passed.
func Healthy(checks []Check) bool {
	for _, c := range checks {
		if !c.OK {
			return false
		}
	}
	return true
}
