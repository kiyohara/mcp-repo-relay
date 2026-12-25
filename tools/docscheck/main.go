// Command docscheck checks the Markdown documents of this repository: that
// relative links and anchors lead somewhere, and that each document keeps the
// rules that rules.go sets for it.
//
//	go run ./tools/docscheck
//
// It runs from the root of the repository, prints one "path:line: message" for
// each problem, and never uses the network: links to other sites are not
// checked. It is a development tool, not part of the product, and uses the
// standard library only.
package main

import (
	"fmt"
	"io"
	"io/fs"
	"os"
)

// Exit codes.
const (
	exitOK       = 0
	exitProblems = 1
	exitFailure  = 2 // wrong usage, or the documents could not be read
)

func main() {
	os.Exit(run(os.Args[1:], os.DirFS("."), rules, os.Stdout, os.Stderr))
}

func run(args []string, root fs.FS, rules []rule, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "docscheck: takes no arguments; run it from the root of the repository: go run ./tools/docscheck")
		return exitFailure
	}
	// Without this, a run in another folder would check something else and pass.
	if _, err := fs.Stat(root, "go.mod"); err != nil {
		fmt.Fprintln(stderr, "docscheck: no go.mod here; run it from the root of the repository")
		return exitFailure
	}
	res, err := check(root, rules)
	if err != nil {
		fmt.Fprintf(stderr, "docscheck: %v\n", err)
		return exitFailure
	}
	for _, p := range res.problems {
		fmt.Fprintf(stdout, "%s:%d: %s\n", p.path, p.line, p.message)
	}
	fmt.Fprintf(stderr, "docscheck: %d documents, %d relative links (%d with an anchor), %d problems\n",
		res.documents, res.links, res.anchors, len(res.problems))
	if len(res.problems) != 0 {
		return exitProblems
	}
	return exitOK
}
