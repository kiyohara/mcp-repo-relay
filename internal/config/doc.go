// Package config loads and validates server definitions: the TOML files in
// .config/mcp-repo-relay/<name>.toml (spec §5.2, docs/dev/design/m1-hub/ §3).
//
// Parse reports every problem it finds in one *Error. No message contains a
// value from the file or the text of the TOML parser: a raw token that was
// pasted into the file by mistake must not be copied into errors and logs.
// Keys (table and key names) are shown.
//
// The package does not resolve secrets, look up executables or read the
// environment. It only checks that a secret reference starts with "op://" or
// "env:"; the secret package checks the rest.
package config
