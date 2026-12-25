// Package secret resolves secret references and keeps the resolved values out
// of logs and error messages (spec §5.3, §7; docs/dev/design/m1-hub/ §4).
//
// A reference is either op://<vault>/<item>[/<section>]/<field>, read with the
// 1Password CLI by [OpProvider], or env:<NAME>, read from a given environment
// by [EnvProvider]. A [Resolver] checks all references without running
// anything, and then resolves them provider by provider.
//
// Three things keep a value from leaking:
//
//   - [Value] prints as "[REDACTED]" through fmt, log/slog, encoding/json and
//     encoding.TextMarshaler. Only [Value.Reveal] returns the value.
//   - [Error] carries the name of the secret and its reference, never a value.
//     The output of `op` is not part of the error text; the last line of its
//     stderr is kept apart in [Error.Detail], for display only.
//   - [Redactor] replaces the values in text that this package did not
//     produce, such as the output of an upstream process.
//
// The package runs `op` only by the absolute path it is given and never looks
// at the environment of its own process (docs/dev/design/m1-hub/ §2.1).
package secret
