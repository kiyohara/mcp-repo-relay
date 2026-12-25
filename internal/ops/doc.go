// Package ops holds the bodies of the operation commands: ps, stop, logs and
// doctor (docs/dev/design/m3-lifecycle/ §7), and init
// (docs/dev/design/m4-github-e2e/ §2). The cli reads the command line, builds
// the environment once (PATH completed and cleaned, §7.1, §8) and calls them;
// they read no environment of their own process.
//
// ps, logs and doctor only look, and stop only asks a hub to stop, with POST
// /_relay/stop (§2.2, O-1, U1). init writes, but only the template of a
// preset, <preset>.toml.example, and the folders that it needs, in the
// repository; it never replaces a file. None of the five creates, removes or
// changes hub.lock, a state directory or a record; none sends a signal to a
// process of a record but signal 0, which only tells whether the pid exists;
// none starts a hub, an upstream, a container or op, and none resolves a
// secret. doctor runs git rev-parse, docker image inspect and docker ps, and
// the self-test of the owner check; stop and logs run git rev-parse when they
// need the root of the repository and --root is not given; init runs git
// rev-parse; ps runs nothing.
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
