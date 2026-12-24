// Command templatecheck runs the starter template privacy checks for scripts/template-privacy.sh.
//
//	templatecheck check [--final] <dir>   manifest, digests and category scan; --final also needs a matching review row
//	templatecheck history <base>          scan every committed version of templates/ since base, read as raw blobs
//	templatecheck attested <reviewed> <current>  fail unless the manifests differ only in attestation fields
//	templatecheck review <dir>            print the review row's commit range when it matches the payload
//	templatecheck tree <dir>              print the payload tree hash a review row records
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/edheltzel/gap/internal/templatecheck"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	usage := func() int {
		fmt.Fprintln(stderr, "usage: templatecheck check [--final] <dir> | history <base> | attested <reviewed> <current> | review <dir> | tree <dir>")
		return 2
	}
	if len(args) == 0 {
		return usage()
	}
	switch args[0] {
	case "check":
		final := len(args) == 3 && args[1] == "--final"
		if len(args) != 2 && !final {
			return usage()
		}
		r, err := templatecheck.Check(args[len(args)-1])
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		for _, p := range r.Problems {
			fmt.Fprintln(stdout, "FAIL", p)
		}
		fmt.Fprintf(stdout, "payload: %d files, tree %s, reviewed %v\n", len(r.Payload), r.Tree, r.Reviewed)
		if len(r.Problems) > 0 {
			return 1
		}
		if final && !r.Reviewed {
			fmt.Fprintln(stdout, "FAIL no review row matches this payload tree; review the payload, then record the review row")
			return 1
		}
		return 0
	case "history":
		if len(args) != 2 {
			return usage()
		}
		problems, err := templatecheck.History(".", args[1])
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		for _, p := range problems {
			fmt.Fprintln(stdout, "FAIL", p)
		}
		if len(problems) > 0 {
			return 1
		}
		return 0
	case "attested":
		if len(args) != 3 {
			return usage()
		}
		var ms [2]*templatecheck.Manifest
		for i, path := range args[1:] {
			raw, err := os.ReadFile(path)
			if err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			if ms[i], err = templatecheck.ParseManifest(string(raw)); err != nil {
				fmt.Fprintln(stdout, "FAIL", err)
				return 1
			}
		}
		if err := templatecheck.Attested(ms[0], ms[1]); err != nil {
			fmt.Fprintln(stdout, "FAIL", err)
			return 1
		}
		return 0
	case "review":
		if len(args) != 2 {
			return usage()
		}
		r, err := templatecheck.Check(args[1])
		if err != nil || !r.Reviewed {
			fmt.Fprintln(stdout, "FAIL no single review row matches this payload tree")
			return 1
		}
		fmt.Fprintln(stdout, r.Review.Fields["commits"])
		return 0
	case "tree":
		if len(args) != 2 {
			return usage()
		}
		payload, err := templatecheck.Payload(args[1])
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		tree, err := templatecheck.TreeHash(filepath.Clean(args[1]), payload)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintln(stdout, tree)
		return 0
	}
	return usage()
}
