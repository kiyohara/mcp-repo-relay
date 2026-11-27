// Package procenv works on the environment that the hub hands to its child
// processes (`op`, `docker` and the command of an exec upstream): it resolves
// an executable name with the PATH of that environment and cleans that PATH.
// The rules are in docs/design/m1-hub.md, §2.1 and §2.3.
//
// An environment is a slice of "NAME=value" strings, as in os.Environ and
// exec.Cmd.Env. Every function takes it as an argument. Nothing in this
// package reads the environment of its own process, changes the working
// directory or runs a program, so a caller (and a test) can tell where a name
// resolves before anything is executed (README §10, D20).
//
// Entries of PATH that are empty or not absolute are never used: [LookPath]
// skips them and [CleanPath] removes them. A shell treats such an entry as the
// working directory. The hub runs with a repository as its working directory,
// so an entry like that would let a file named `op` or `docker` in the
// repository run in place of the real one. Nothing is ever added to PATH and
// the order of the remaining entries is kept.
//
// The package assumes a Unix-like system: PATH entries are separated by ":"
// and an absolute path starts with "/".
package procenv
