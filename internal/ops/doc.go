// Package ops holds the bodies of the operation commands: ps, stop, logs and
// doctor (docs/design/m3-lifecycle.md §7). The cli reads the command line,
// builds the environment once (PATH completed and cleaned, §7.1, §8) and
// calls them; they read no environment of their own process.
//
// Every command only looks (§2.2, O-1, U1): none of them creates, removes or
// changes hub.lock, a state directory or a record; none sends a signal to a
// process of a record but signal 0, which only tells whether the pid exists;
// none starts a hub, an upstream, a container or op, and none resolves a
// secret. doctor runs git rev-parse, docker image inspect and docker ps, and
// the self-test of the owner check; ps runs nothing.
//
// What they write follows §10.2: a value of the definition that may hold a
// token ([inject.*] values, args, the names of env: references), bytes that a
// hub or an upstream chose (strings of a health answer that are not fixed
// values, the output of docker, the content of a .rejected record) and the
// words of an error of another package are never written. An error of
// internal/state is shown as a fixed class only: its chain may hold a path
// read from a record. Paths, server names and the values of the records are
// written in Go's %q form, so that a control character or a line break cannot
// change the shape of a line.
package ops
