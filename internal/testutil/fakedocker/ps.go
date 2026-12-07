package fakedocker

import (
	"bytes"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/template"
)

// psUsage is the only shape of `docker ps` that the fake accepts.
const psUsage = "docker ps [-a] [--no-trunc] [--filter label=<key>[=<value>]]... --format <template>"

// shortIDLength is how much of the id `docker ps` shows without --no-trunc.
const shortIDLength = 12

// labelFilter is one --filter label=<key>[=<value>].
type labelFilter struct {
	key      string
	value    string
	hasValue bool
}

func (f labelFilter) match(labels map[string]string) bool {
	value, ok := labels[f.key]
	return ok && (!f.hasValue || value == f.value)
}

// psRow is what the template of --format sees for one container. Its methods
// have the names of the fields of `docker ps --format` that the fake knows;
// any other field makes the template fail (exit code 64).
type psRow struct {
	rec     stateRecord
	noTrunc bool
}

// ID is the id of the container, its first 12 digits without --no-trunc.
func (r psRow) ID() string {
	if r.noTrunc || len(r.rec.ID) <= shortIDLength {
		return r.rec.ID
	}
	return r.rec.ID[:shortIDLength]
}

// Names is the name of the container.
func (r psRow) Names() string { return r.rec.Name }

// Image is the image argument of `docker run`.
func (r psRow) Image() string { return r.rec.Image }

// Labels is every label as key=value, sorted by key, separated by commas.
func (r psRow) Labels() string {
	keys := make([]string, 0, len(r.rec.Labels))
	for key := range r.rec.Labels {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+r.rec.Labels[key])
	}
	return strings.Join(parts, ",")
}

// Label is the value of one label, or "" if the container does not have it.
func (r psRow) Label(key string) string { return r.rec.Labels[key] }

// State is always "running": the fake lists only running containers.
func (r psRow) State() string { return "running" }

// Status is always "Up".
func (r psRow) Status() string { return "Up" }

// cmdPs is `docker ps [-a] [--no-trunc] [--filter label=...]... --format ...`:
// one line per running container that has every label of the filters, sorted
// by name. -a changes nothing: a container of the fake that has ended is
// gone (--rm). The output follows the template of --format, which is
// required; the fake has no table of its own.
func cmdPs(args []string, s settings, stdout, stderr io.Writer, misuse misuseFunc) int {
	usage := func(why string) int {
		return misuse("docker ps: %s; the only accepted form is: %s", why, psUsage)
	}
	var (
		filters   []labelFilter
		format    string
		hasFormat bool
		noTrunc   bool
	)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, inline, hasInline := strings.Cut(arg, "=")
		value := inline
		switch name {
		case "-a", "--all", "--no-trunc":
			if hasInline {
				return usage(name + " takes no value")
			}
			if name == "--no-trunc" {
				noTrunc = true
			}
			continue
		case "--filter", "--format":
			if !hasInline {
				if i+1 >= len(args) {
					return usage(name + " needs a value")
				}
				i++
				value = args[i]
			}
		default:
			flagName, _, _ := strings.Cut(arg, "=")
			return usage("unsupported flag or argument: " + flagName)
		}
		if name == "--format" {
			if hasFormat {
				return usage("--format is given twice")
			}
			format, hasFormat = value, true
			continue
		}
		kind, rest, ok := strings.Cut(value, "=")
		if !ok || kind != "label" {
			return usage("only label filters are supported")
		}
		key, labelValue, hasValue := strings.Cut(rest, "=")
		if key == "" {
			return usage("a label filter needs a key")
		}
		filters = append(filters, labelFilter{key: key, value: labelValue, hasValue: hasValue})
	}
	if !hasFormat {
		return usage("--format is missing")
	}
	if strings.HasPrefix(strings.TrimSpace(format), "table") {
		return usage("table formats are not supported")
	}
	tmpl, err := template.New("ps").Parse(format)
	if err != nil {
		return usage("the template of --format does not parse")
	}

	if daemonDown(s, stderr) {
		return ExitDockerError
	}
	if s.fails[FailPsFails] {
		fmt.Fprintf(stderr, "%scannot list containers (%s=%s)\n", msgDaemon, EnvFail, FailPsFails)
		return ExitDockerError
	}
	records, err := listRecords(s.stateDir)
	if err != nil {
		return misuse("docker ps: %v", err)
	}
	var out bytes.Buffer
	for _, rec := range records {
		if !slices.ContainsFunc(filters, func(f labelFilter) bool { return !f.match(rec.Labels) }) {
			var line bytes.Buffer
			if err := tmpl.Execute(&line, psRow{rec: rec, noTrunc: noTrunc}); err != nil {
				return usage("the template of --format uses a field the fake does not have (it knows ID, Names, Image, Labels, Label, State, Status)")
			}
			line.WriteByte('\n')
			out.Write(line.Bytes())
			if s.fails[FailPsDuplicate] {
				out.Write(line.Bytes())
			}
		}
	}
	data := out.Bytes()
	if s.fails[FailPsTruncated] && len(data) > 0 {
		// The output ends in the middle of its last line, without the line
		// break, and the exit code is still 0.
		body := data[:len(data)-1]
		start := bytes.LastIndexByte(body, '\n') + 1
		data = body[:start+(len(body)-start+1)/2]
	}
	_, _ = stdout.Write(data)
	return 0
}
