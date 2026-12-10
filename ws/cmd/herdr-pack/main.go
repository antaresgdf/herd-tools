// Command herdr-pack writes a reproducible .tar.gz for a release (see package
// pack). tools/dist.mjs runs it; it is not part of a release.
//
//	herdr-pack -C DIR -o OUT.tar.gz [ENTRY...]   entries relative to DIR, default "."
package main

import (
	"flag"
	"fmt"
	"os"

	"herdr-tools/ws/internal/pack"
)

func main() {
	dir := flag.String("C", ".", "the folder the entries are in")
	out := flag.String("o", "", "the archive to write")
	flag.Parse()
	entries := flag.Args()
	if len(entries) == 0 {
		entries = []string{"."}
	}
	if *out == "" {
		fmt.Fprintln(os.Stderr, "usage: herdr-pack -C DIR -o OUT.tar.gz [ENTRY...]")
		os.Exit(2)
	}
	if err := pack.Write(*dir, entries, *out); err != nil {
		fmt.Fprintln(os.Stderr, "herdr-pack:", err)
		os.Exit(1)
	}
}
