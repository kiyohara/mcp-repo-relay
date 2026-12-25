// Package preset holds the templates of the server definitions that init
// writes: <name>.toml.example for each preset (docs/dev/design/m4-github-e2e/
// §2). It only embeds the files, and depends on no other package of this
// module.
package preset

import (
	"embed"
	"io/fs"
	"slices"
	"strings"
)

// suffix ends the name of each template file.
const suffix = ".toml.example"

//go:embed *.toml.example
var files embed.FS

// Names returns the names of the presets, sorted.
func Names() []string {
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		// The embedded folder can always be listed.
		panic("preset: the embedded templates cannot be listed")
	}
	var names []string
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), suffix); ok && !e.IsDir() {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// Example returns the bytes of <name>.toml.example, and false when there is
// no preset of that name. The bytes are the embedded file, never modified.
func Example(name string) ([]byte, bool) {
	if !slices.Contains(Names(), name) {
		return nil, false
	}
	// A copy: embed.FS gives a new slice on each read, so a caller that
	// changes it changes nothing here.
	data, err := files.ReadFile(name + suffix)
	if err != nil {
		return nil, false
	}
	return data, true
}
