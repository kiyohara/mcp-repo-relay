package secret

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

// Kind classifies a failure to check or resolve a secret reference. It is
// decided only by whether the executable could be started, the state of the
// context, the exit code and the shape of the output; never by the text that
// `op` prints.
type Kind int

// The kinds of failure.
const (
	// KindInvalidRef is a reference whose form is wrong.
	KindInvalidRef Kind = iota + 1
	// KindUnsupportedScheme is a reference with a scheme that no Provider handles.
	KindUnsupportedScheme
	// KindUnavailable is an executable that could not be started.
	KindUnavailable
	// KindTimeout is a context deadline that passed.
	KindTimeout
	// KindCanceled is a canceled context.
	KindCanceled
	// KindFailed is an exit code other than 0.
	KindFailed
	// KindNotSet is an env: reference to a variable that is unset or empty.
	KindNotSet
	// KindInvalidValue is exit code 0 with an empty or oversized stdout.
	KindInvalidValue
)

// String returns a short name of the kind for messages and logs.
func (k Kind) String() string {
	switch k {
	case KindInvalidRef:
		return "invalid reference"
	case KindUnsupportedScheme:
		return "unsupported scheme"
	case KindUnavailable:
		return "unavailable"
	case KindTimeout:
		return "timeout"
	case KindCanceled:
		return "canceled"
	case KindFailed:
		return "failed"
	case KindNotSet:
		return "not set"
	case KindInvalidValue:
		return "invalid value"
	}
	return "Kind(" + strconv.Itoa(int(k)) + ")"
}

// Error is the error of every check and resolution in this package. It never
// holds a secret value.
type Error struct {
	Kind Kind
	// Name is the name of the secret. A Resolver sets it; a Provider leaves it
	// empty.
	Name string
	// Ref is the reference as it was given. Error() prints it only when it is
	// a well-formed op:// reference. It does not print what was rejected as a
	// reference (KindInvalidRef, KindUnsupportedScheme), which can be
	// anything, and it does not print an env: reference: a token pasted after
	// "env:" has the form of a variable name. Whoever logs Ref itself, or
	// prints the struct with %#v, has to keep that in mind.
	Ref string
	// ExitCode is the exit code of the executable (KindFailed only; -1 when a
	// signal ended it).
	ExitCode int
	// Detail is the last line of the executable's stderr, without control
	// characters and cut to 300 characters (KindFailed only). It is for
	// display only and is not part of Error(): show or log it next to the
	// error, and never branch on it.
	Detail string
	// Err is the underlying error, if any.
	Err error
}

// Error returns a message with the name of the secret and, for a well-formed
// op:// reference, the reference. It contains no secret value, no output of
// the executable and no name of an environment variable.
func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	var b strings.Builder
	if e.Name != "" {
		b.WriteString("secret " + strconv.Quote(e.Name) + ": ")
	}
	// What was being read, in words that are safe to print.
	source := "the secret"
	switch SchemeOf(e.Ref) {
	case opScheme:
		source = strconv.Quote(e.Ref)
	case envScheme:
		source = "the environment variable"
	}
	switch e.Kind {
	case KindInvalidRef:
		b.WriteString("invalid secret reference")
	case KindUnsupportedScheme:
		b.WriteString("secret reference has no supported scheme")
	case KindUnavailable:
		b.WriteString("cannot start the command that reads " + source)
	case KindTimeout:
		b.WriteString("timed out reading " + source)
	case KindCanceled:
		b.WriteString("canceled while reading " + source)
	case KindFailed:
		b.WriteString("reading " + source + " failed")
	case KindNotSet:
		b.WriteString("the environment variable is not set or is empty")
	case KindInvalidValue:
		b.WriteString("reading " + source + " returned an unusable value")
	default:
		b.WriteString("secret error (" + e.Kind.String() + ")")
	}
	if e.Err != nil {
		b.WriteString(": " + e.Err.Error())
	}
	return b.String()
}

// Unwrap returns the underlying error.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// contextError turns the error of a done context into KindTimeout or
// KindCanceled. errors.Is still finds the context error.
func contextError(ref string, err error) *Error {
	kind := KindCanceled
	if errors.Is(err, context.DeadlineExceeded) {
		kind = KindTimeout
	}
	return &Error{Kind: kind, Ref: ref, Err: err}
}

// withName returns a copy of the *Error in err with Name set. An error of
// another type is wrapped in an *Error of the given kind.
func withName(err error, name, ref string, fallback Kind) *Error {
	var e *Error
	if !errors.As(err, &e) || e == nil {
		return &Error{Kind: fallback, Name: name, Ref: ref, Err: err}
	}
	named := *e
	named.Name = name
	if named.Ref == "" {
		named.Ref = ref
	}
	return &named
}
