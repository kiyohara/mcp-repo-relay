package secret_test

import (
	"bytes"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/secret"
)

const placeholder = "[REDACTED]"

// Compile-time checks of the interfaces a Value hides behind.
var (
	_ fmt.Formatter          = secret.Value{}
	_ slog.LogValuer         = secret.Value{}
	_ encoding.TextMarshaler = secret.Value{}
	_ json.Marshaler         = secret.Value{}
)

func TestValueReveal(t *testing.T) {
	if got := secret.NewValue(dummyToken).Reveal(); got != dummyToken {
		t.Error("Reveal does not return the wrapped value")
	}
	if got := secret.NewValue("").Reveal(); got != "" {
		t.Errorf("Reveal of an empty value has %d bytes, want 0", len(got))
	}
	var zero secret.Value
	if got := zero.Reveal(); got != "" {
		t.Errorf("Reveal of the zero Value has %d bytes, want 0", len(got))
	}
}

type exportedHolder struct {
	Name  string
	Token secret.Value
}

type unexportedHolder struct {
	name  string
	token secret.Value
}

type pointerHolder struct {
	Token *secret.Value
}

func TestValueFmt(t *testing.T) {
	v := secret.NewValue(dummyToken)
	verbs := []string{
		"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d", "%c", "%U", "%b", "%o", "%e", "%g", "%t", "%p",
		"%10v", "%-10s", "%.3s", "% x", "%#x", "%+q", "%08d", "%z",
	}
	holders := map[string]any{
		"value":            v,
		"pointer":          &v,
		"exported field":   exportedHolder{"n", v},
		"*exported field":  &exportedHolder{"n", v},
		"unexported field": unexportedHolder{"n", v},
		"pointer field":    pointerHolder{&v},
		"slice":            []secret.Value{v, v},
		"array":            [1]secret.Value{v},
		"map":              map[string]secret.Value{"k": v},
		"any slice":        []any{v, &v},
		"nested":           map[string][]exportedHolder{"k": {{"n", v}}},
		"zero":             secret.Value{},
	}
	for name, holder := range holders {
		for _, verb := range verbs {
			requireNoLeak(t, fmt.Sprintf("Sprintf(%q) of %s", verb, name), fmt.Sprintf(verb, holder), dummyToken)
		}
		requireNoLeak(t, "Sprint of "+name, fmt.Sprint(holder), dummyToken)
		requireNoLeak(t, "Sprintln of "+name, fmt.Sprintln(holder), dummyToken)
		requireNoLeak(t, "Errorf of "+name, fmt.Errorf("wrapped: %v", holder).Error(), dummyToken)
	}

	// Where fmt can call the method, the output is the placeholder itself.
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		if got := fmt.Sprintf(verb, v); got != placeholder {
			t.Errorf("Sprintf(%q) = %q, want %q", verb, got, placeholder)
		}
	}
	if got := fmt.Sprintf("%v", exportedHolder{"n", v}); got != "{n "+placeholder+"}" {
		t.Errorf("exported field prints as %q", got)
	}
	if got := fmt.Sprint(secret.Value{}); got != placeholder {
		t.Errorf("zero Value prints as %q, want %q", got, placeholder)
	}
	// fmt cannot call methods on an unexported field, so the placeholder is
	// not expected there. The closure keeps the value out of reach (the loop
	// above covers it): what prints is the address of a function.
}

func TestValueSlog(t *testing.T) {
	v := secret.NewValue(dummyToken)
	handlers := map[string]func(*bytes.Buffer) slog.Handler{
		"text": func(b *bytes.Buffer) slog.Handler {
			return slog.NewTextHandler(b, &slog.HandlerOptions{Level: slog.LevelDebug, AddSource: true})
		},
		"json": func(b *bytes.Buffer) slog.Handler {
			return slog.NewJSONHandler(b, &slog.HandlerOptions{Level: slog.LevelDebug})
		},
	}
	for name, newHandler := range handlers {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			logger := slog.New(newHandler(&buf)).With("with", v)
			logger.Info("attrs",
				"value", v,
				"pointer", &v,
				slog.Any("any", v),
				slog.Group("group", slog.Any("inner", v)),
				"exported", exportedHolder{"n", v},
				"unexported", unexportedHolder{"n", v},
				"pointer field", pointerHolder{&v},
				"slice", []secret.Value{v},
				"map", map[string]secret.Value{"k": v},
				"error", fmt.Errorf("wrapped: %v", v),
				"joined", errors.Join(fmt.Errorf("a %s", v), fmt.Errorf("b %+v", exportedHolder{"n", v})),
			)
			logger.WithGroup("g").Debug(fmt.Sprintf("message %v %s", v, v), "value", v)
			out := buf.String()
			requireNoLeak(t, name+" log", out, dummyToken)
			if !strings.Contains(out, placeholder) {
				t.Errorf("%s log has no %q", name, placeholder)
			}
		})
	}
}

func TestValueJSON(t *testing.T) {
	v := secret.NewValue(dummyToken)
	inputs := map[string]any{
		"value":           v,
		"pointer":         &v,
		"exported field":  exportedHolder{"n", v},
		"*exported field": &exportedHolder{"n", v},
		"pointer field":   pointerHolder{&v},
		"slice":           []secret.Value{v},
		"map":             map[string]secret.Value{"k": v},
		"any":             []any{v, map[string]any{"k": &v}},
		"zero":            secret.Value{},
	}
	for name, in := range inputs {
		out, err := json.Marshal(in)
		if err != nil {
			t.Errorf("Marshal(%s): %v", name, err)
			continue
		}
		requireNoLeak(t, "json of "+name, string(out), dummyToken)
		if !strings.Contains(string(out), placeholder) {
			t.Errorf("json of %s = %s, want it to contain %q", name, out, placeholder)
		}
		indented, err := json.MarshalIndent(in, "", "  ")
		if err != nil {
			t.Errorf("MarshalIndent(%s): %v", name, err)
			continue
		}
		requireNoLeak(t, "indented json of "+name, string(indented), dummyToken)
	}

	if out, err := json.Marshal(v); err != nil || string(out) != `"`+placeholder+`"` {
		t.Errorf("Marshal(value) = %s, %v", out, err)
	}
	if out, err := v.MarshalText(); err != nil || string(out) != placeholder {
		t.Errorf("MarshalText = %s, %v", out, err)
	}
}
