package secret

import (
	"fmt"
	"io"
	"log/slog"
)

// redacted is what stands in for a secret value wherever one would be shown.
const redacted = "[REDACTED]"

// Value is a resolved secret. Printing it with fmt, log/slog, encoding/json
// or as text gives "[REDACTED]"; only Reveal returns the value.
//
// The value lives in a closure and not in a string field: a struct that holds
// a Value in an unexported field prints the address of a function, not the
// value, when it is formatted with %v.
type Value struct{ reveal func() string }

// NewValue wraps s.
func NewValue(s string) Value {
	return Value{reveal: func() string { return s }}
}

// Reveal returns the value. The zero Value gives "".
func (v Value) Reveal() string {
	if v.reveal == nil {
		return ""
	}
	return v.reveal()
}

// Format implements fmt.Formatter. Every verb prints "[REDACTED]".
func (v Value) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, redacted)
}

// LogValue implements slog.LogValuer.
func (v Value) LogValue() slog.Value {
	return slog.StringValue(redacted)
}

// MarshalText implements encoding.TextMarshaler.
func (v Value) MarshalText() ([]byte, error) {
	return []byte(redacted), nil
}

// MarshalJSON implements json.Marshaler.
func (v Value) MarshalJSON() ([]byte, error) {
	return []byte(`"` + redacted + `"`), nil
}
