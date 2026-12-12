package install

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Several computers' Herdr can use one machine, each with the release it
// runs itself: the mods there call versions/<their version>/bin, not current
// (shared/tools.js). So a release installed for another computer goes in
// beside the others (Options.KeepNewer), and a release stays while a mod
// still calls it: the mods touch UsedFile in it when they check it.

// UsedFile in a release folder: its modification time is when a mod last checked that release.
const UsedFile = ".used"

// KeepUnused is how long a release no mod checked stays, beside the one in use and the one before it.
const KeepUnused = 30 * 24 * time.Hour

// markUsed records that the release folder dir is in use now.
func markUsed(dir string) error {
	now := time.Now()
	f := filepath.Join(dir, UsedFile)
	if err := os.Chtimes(f, now, now); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.WriteFile(f, nil, 0o644)
}

// usedSince says whether a mod checked the release folder dir after t.
func usedSince(dir string, t time.Time) bool {
	info, err := os.Stat(filepath.Join(dir, UsedFile))
	return err == nil && info.ModTime().After(t)
}

// compareVersions orders release versions MAJOR.MINOR.PATCH, with an
// optional -suffix (a pre-release) before the plain version: -1, 0 or 1.
func compareVersions(a, b string) (int, error) {
	pa, sa, err := parseVersion(a)
	if err != nil {
		return 0, err
	}
	pb, sb, err := parseVersion(b)
	if err != nil {
		return 0, err
	}
	for i := range pa {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1, nil
			}
			return 1, nil
		}
	}
	switch {
	case sa == sb:
		return 0, nil
	case sa == "":
		return 1, nil
	case sb == "":
		return -1, nil
	}
	return comparePre(sa, sb), nil
}

// comparePre orders pre-release suffixes as semver does: dot-separated
// parts, numbers by value and before words, and a shorter list first when
// the rest is equal. Parts mixing letters and digits ("rc10") compare their
// letters, then their number, so rc9 comes before rc10.
func comparePre(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		if c := comparePart(pa[i], pb[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(pa) < len(pb):
		return -1
	case len(pa) > len(pb):
		return 1
	}
	return 0
}

func comparePart(a, b string) int {
	wa, na := splitDigits(a)
	wb, nb := splitDigits(b)
	switch {
	case wa != wb:
		return strings.Compare(wa, wb)
	case na != nb:
		if na < nb {
			return -1
		}
		return 1
	}
	return 0
}

// splitDigits splits "rc10" into "rc" and 10; a part without trailing digits has -1.
func splitDigits(s string) (string, int) {
	i := len(s)
	for i > 0 && s[i-1] >= '0' && s[i-1] <= '9' {
		i--
	}
	if i == len(s) {
		return s, -1
	}
	n, err := strconv.Atoi(s[i:])
	if err != nil {
		return s, -1
	}
	return s[:i], n
}

func parseVersion(v string) ([3]int, string, error) {
	var out [3]int
	core, suffix, _ := strings.Cut(v, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return out, "", fmt.Errorf("version %q is not MAJOR.MINOR.PATCH", v)
	}
	for i, s := range parts {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			return out, "", fmt.Errorf("version %q is not MAJOR.MINOR.PATCH", v)
		}
		out[i] = n
	}
	return out, suffix, nil
}
