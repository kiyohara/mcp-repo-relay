package config

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func secretRef(name string) Ref { return Ref{Namespace: NamespaceSecrets, Name: name} }

func TestTemplateRefs(t *testing.T) {
	cases := []struct {
		raw  string
		want []Ref
	}{
		{"", nil},
		{"plain text", nil},
		{"${port}", []Ref{RefPort}},
		{"Bearer ${secrets.GITHUB_TOKEN}", []Ref{secretRef("GITHUB_TOKEN")}},
		// Each placeholder once, in the order of the first appearance.
		{"${secrets.B}:${port}:${secrets.A}:${secrets.B}:${port}", []Ref{secretRef("B"), RefPort, secretRef("A")}},
		// "$$" is a literal "$", so "$${port}" is not a placeholder.
		{"$${port}", nil},
		{"$$${port}", []Ref{RefPort}},
		{"$port {port} $ }", nil},
	}
	for _, c := range cases {
		got := Template{raw: c.raw}.Refs()
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("Refs of %q = %v, want %v", c.raw, got, c.want)
		}
	}
}

func TestTemplateExpand(t *testing.T) {
	values := map[Ref]string{
		RefPort:        "49152",
		secretRef("A"): "value-a",
		secretRef("B"): "",
	}
	lookup := func(r Ref) (string, bool) {
		v, ok := values[r]
		return v, ok
	}
	cases := []struct {
		raw  string
		want string
	}{
		{"", ""},
		{"plain text", "plain text"},
		{"--port=${port}", "--port=49152"},
		{"Bearer ${secrets.A}", "Bearer value-a"},
		{"${secrets.A}${secrets.A}${port}", "value-avalue-a49152"},
		// A value may be empty.
		{"[${secrets.B}]", "[]"},
		// "$$" is one "$"; a "$" before anything but "{" and "$" stays.
		{"5$$", "5$"},
		{"$$${port}", "$49152"},
		{"$${port}", "${port}"},
		{"$$$$", "$$"},
		{"a$b $ c$", "a$b $ c$"},
		{"$", "$"},
		{"100% {port} }", "100% {port} }"},
	}
	for _, c := range cases {
		got, err := Template{raw: c.raw}.Expand(lookup)
		if err != nil {
			t.Errorf("Expand(%q) failed: %v", c.raw, err)
			continue
		}
		if got != c.want {
			t.Errorf("Expand(%q) = %q, want %q", c.raw, got, c.want)
		}
	}
}

// The result of an expansion is not scanned again: a value that looks like a
// placeholder, or contains "$$", comes out as it is.
func TestTemplateExpandOnce(t *testing.T) {
	lookup := func(r Ref) (string, bool) {
		switch r {
		case secretRef("A"):
			return "${port} ${secrets.B} $$", true
		case RefPort:
			return "1", true
		}
		return "", false
	}
	got, err := Template{raw: "${secrets.A}|${port}"}.Expand(lookup)
	if err != nil {
		t.Fatalf("Expand failed: %v", err)
	}
	if want := "${port} ${secrets.B} $$|1"; got != want {
		t.Errorf("Expand = %q, want %q", got, want)
	}
}

func TestTemplateExpandUnresolved(t *testing.T) {
	const secret = "github_pat_dummyA1"
	onlyA := func(r Ref) (string, bool) {
		if r == secretRef("A") {
			return secret, true
		}
		return "", false
	}
	cases := []struct {
		name   string
		raw    string
		lookup func(Ref) (string, bool)
		names  string // the placeholder the error has to name
	}{
		{"unknown secret", "${secrets.A} ${secrets.MISSING}", onlyA, "${secrets.MISSING}"},
		{"no port", "${secrets.A}:${port}", onlyA, "${port}"},
		{"nil lookup", "${port}", nil, "${port}"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Template{raw: c.raw}.Expand(c.lookup)
			if !errors.Is(err, ErrUnresolved) {
				t.Fatalf("Expand = %q, %v; want an error that wraps ErrUnresolved", got, err)
			}
			if got != "" {
				t.Errorf("Expand returned %q together with an error", got)
			}
			if !strings.Contains(err.Error(), c.names) {
				t.Errorf("error = %q, want it to name %s", err, c.names)
			}
			// What was already expanded must not be in the error.
			if strings.Contains(err.Error(), secret) {
				t.Errorf("the error contains a resolved value")
			}
		})
	}

	// A template without placeholders needs no lookup.
	if got, err := (Template{raw: "http"}).Expand(nil); err != nil || got != "http" {
		t.Errorf("Expand(nil) of a plain template = %q, %v; want %q", got, err, "http")
	}
}

func TestTemplateString(t *testing.T) {
	const raw = "Bearer ${secrets.A} $$ ${port}"
	tmpl := Template{raw: raw}
	if got := tmpl.String(); got != raw {
		t.Errorf("String() = %q, want %q", got, raw)
	}
	var zero Template
	if zero.String() != "" || zero.Refs() != nil {
		t.Errorf("the zero Template is not empty: %q, %v", zero.String(), zero.Refs())
	}
	if got, err := zero.Expand(nil); err != nil || got != "" {
		t.Errorf("Expand of the zero Template = %q, %v", got, err)
	}
}

// scanTemplate reports every problem and still returns the placeholders it
// could read (Parse uses them to tell which secrets are used).
func TestScanTemplateProblems(t *testing.T) {
	cases := []struct {
		raw    string
		issues []templateIssue
		refs   []Ref
	}{
		{"${", []templateIssue{issueUnclosed}, nil},
		{"a ${port", []templateIssue{issueUnclosed}, nil},
		{"${port} ${secrets.A", []templateIssue{issueUnclosed}, []Ref{RefPort}},
		{"${}", []templateIssue{issueUnknown}, nil},
		{"${PORT}", []templateIssue{issueUnknown}, nil},
		{"${ port }", []templateIssue{issueUnknown}, nil},
		{"${secrets}", []templateIssue{issueUnknown}, nil},
		{"${secrets.}", []templateIssue{issueUnknown}, nil},
		{"${secrets.1A}", []templateIssue{issueUnknown}, nil},
		{"${secrets.A-B}", []templateIssue{issueUnknown}, nil},
		{"${secrets.A.B}", []templateIssue{issueUnknown}, nil},
		{"${secret.A}", []templateIssue{issueUnknown}, nil},
		{"${env.HOME}", []templateIssue{issueUnknown}, nil},
		{"${a} ${secrets.A} ${b} ${port} ${c", []templateIssue{issueUnknown, issueUnknown, issueUnclosed}, []Ref{secretRef("A"), RefPort}},
	}
	for _, c := range cases {
		segs, issues := scanTemplate(c.raw)
		if !reflect.DeepEqual(issues, c.issues) {
			t.Errorf("issues of %q = %v, want %v", c.raw, issues, c.issues)
		}
		var refs []Ref
		for _, s := range segs {
			if s.isRef {
				refs = append(refs, s.ref)
			}
		}
		if !reflect.DeepEqual(refs, c.refs) {
			t.Errorf("refs of %q = %v, want %v", c.raw, refs, c.refs)
		}
		// Expand refuses a template with a problem (Parse never returns one).
		if _, err := (Template{raw: c.raw}).Expand(func(Ref) (string, bool) { return "x", true }); err == nil {
			t.Errorf("Expand(%q) succeeded", c.raw)
		} else if errors.Is(err, ErrUnresolved) {
			t.Errorf("Expand(%q) = %v, want an error that is not ErrUnresolved", c.raw, err)
		}
	}
}

func TestCheckHeaderValue(t *testing.T) {
	for b := 0; b < 256; b++ {
		v := "github_pat_dummy" + string([]byte{byte(b)}) + "A1"
		err := CheckHeaderValue(v)
		wantErr := b < 0x20 || b == 0x7f
		if (err != nil) != wantErr {
			t.Errorf("CheckHeaderValue with byte 0x%02X: error = %v, want error: %v", b, err, wantErr)
		}
		if err != nil {
			if off, found := leakOffset(err.Error(), v, 4); found {
				t.Errorf("the error for byte 0x%02X contains 4 bytes of the value (at offset %d)", b, off)
			}
		}
	}
	for _, v := range []string{"", "Bearer github_pat_dummyA1", "a,b;c=d \"quoted\"", "café"} {
		if err := CheckHeaderValue(v); err != nil {
			t.Errorf("CheckHeaderValue(%q) = %v, want nil", v, err)
		}
	}
}
