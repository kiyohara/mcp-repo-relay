package secret_test

import (
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/secret"
)

const (
	maxLine     = 64 << 10
	droppedLine = "[line longer than 64 KiB dropped]\n"
)

func newRedactor(values ...string) *secret.Redactor {
	wrapped := make([]secret.Value, len(values))
	for i, v := range values {
		wrapped[i] = secret.NewValue(v)
	}
	return secret.NewRedactor(wrapped...)
}

func TestRedact(t *testing.T) {
	const (
		eight = "abcd1234" // exactly 8 bytes: redacted
		seven = "abcd123"  // 7 bytes: left alone
		outer = "prefix-SECRET-outer"
		inner = "SECRET-o" // part of outer
		left  = "0123456789abcdef"
		right = "89abcdefGHIJKLMN" // starts inside the end of left
		multi = "first-line-of-key\r\nsecond-line-of-key\nshort\n"
		raw   = "\x00\x01\xfe\xff\x80binary"
	)
	tests := []struct {
		name   string
		values []string
		in     string
		want   string
	}{
		{"one value", []string{dummyToken}, "Authorization: Bearer " + dummyToken + " end", "Authorization: Bearer [REDACTED] end"},
		{"whole line", []string{dummyToken}, dummyToken, "[REDACTED]"},
		{"twice", []string{dummyToken}, dummyToken + " and " + dummyToken + "\n", "[REDACTED] and [REDACTED]\n"},
		{"two values", []string{dummyToken, dummyToken2}, "a=" + dummyToken2 + " b=" + dummyToken, "a=[REDACTED] b=[REDACTED]"},
		{"touching", []string{dummyToken}, dummyToken + dummyToken, "[REDACTED]"},
		{"8 bytes", []string{eight}, "x" + eight + "x", "x[REDACTED]x"},
		{"7 bytes", []string{seven}, "x" + seven + "x", "x" + seven + "x"},
		{"value inside another", []string{inner, outer}, "<" + outer + "> <" + inner + ">", "<[REDACTED]> <[REDACTED]>"},
		{"value inside another, other order", []string{outer, inner}, "<" + outer + ">", "<[REDACTED]>"},
		{"overlapping values", []string{left, right}, "<0123456789abcdefGHIJKLMN>", "<[REDACTED]>"},
		{"overlapping values, other order", []string{right, left}, "<0123456789abcdefGHIJKLMN>", "<[REDACTED]>"},
		{"overlap with itself", []string{"aaaaaaaa"}, "<aaaaaaaaaaaa>", "<[REDACTED]>"},
		{"line of a value", []string{multi}, "key: first-line-of-key", "key: [REDACTED]"},
		{"line of a value with CRLF", []string{multi}, "first-line-of-key\r\n", "[REDACTED]\r\n"},
		{"second line of a value", []string{multi}, "second-line-of-key\n", "[REDACTED]\n"},
		{"short line of a value", []string{multi}, "short\n", "short\n"},
		{"bytes that are not text", []string{raw}, "<" + raw + ">", "<[REDACTED]>"},
		{"no match", []string{dummyToken}, "nothing to see", "nothing to see"},
		{"almost", []string{dummyToken}, dummyToken[:len(dummyToken)-1], dummyToken[:len(dummyToken)-1]},
		{"empty line", []string{dummyToken}, "", ""},
		{"no values", nil, "text " + eight, "text " + eight},
		{"empty value", []string{""}, "text " + eight, "text " + eight},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := []byte(tt.in)
			got := string(newRedactor(tt.values...).Redact(in))
			if got != tt.want {
				t.Errorf("Redact gives %d bytes that differ from the %d expected", len(got), len(tt.want))
			}
			if string(in) != tt.in {
				t.Error("Redact changed its input")
			}
		})
	}
}

func TestRedactZeroValues(t *testing.T) {
	line := []byte("text " + dummyToken)
	var nilRedactor *secret.Redactor
	if got := nilRedactor.Redact(line); string(got) != string(line) {
		t.Error("a nil Redactor changes the line")
	}
	if got := (&secret.Redactor{}).Redact(line); string(got) != string(line) {
		t.Error("a zero Redactor changes the line")
	}
	if got := secret.NewRedactor(secret.Value{}).Redact(line); string(got) != string(line) {
		t.Error("a Redactor of the zero Value changes the line")
	}
	if got := newRedactor(dummyToken).Redact(nil); len(got) != 0 {
		t.Error("Redact(nil) returns something")
	}
}

// recorder keeps every Write as one entry and notices overlapping calls.
type recorder struct {
	mu       sync.Mutex
	writes   []string
	busy     atomic.Bool
	overlaps atomic.Int32
	failNext error
}

func (r *recorder) Write(p []byte) (int, error) {
	if !r.busy.CompareAndSwap(false, true) {
		r.overlaps.Add(1)
	}
	runtime.Gosched() // widen the window for an overlapping call
	r.mu.Lock()
	defer r.mu.Unlock()
	defer r.busy.Store(false)
	if err := r.failNext; err != nil {
		r.failNext = nil
		return 0, err
	}
	r.writes = append(r.writes, string(p))
	return len(p), nil
}

func (r *recorder) all() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.writes, "")
}

// requireWholeLines checks that every write was exactly one line.
func (r *recorder) requireWholeLines(t *testing.T) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, w := range r.writes {
		if strings.Count(w, "\n") != 1 || !strings.HasSuffix(w, "\n") {
			t.Errorf("write #%d (%d bytes) is not exactly one line", i, len(w))
		}
	}
	if n := r.overlaps.Load(); n != 0 {
		t.Errorf("%d writes overlapped", n)
	}
}

func mustWrite(t *testing.T, w io.Writer, s string) {
	t.Helper()
	n, err := io.WriteString(w, s)
	if err != nil || n != len(s) {
		t.Fatalf("Write = %d, %v; want %d, nil", n, err, len(s))
	}
}

func TestWriterFindsValuesAcrossWrites(t *testing.T) {
	text := "start " + dummyToken + " middle " + dummyToken2 + " end\n" +
		dummyToken + "\n" +
		"\n" +
		"plain line\r\n" +
		"last " + dummyToken2 + dummyToken + "\n"
	want := "start [REDACTED] middle [REDACTED] end\n" +
		"[REDACTED]\n" +
		"\n" +
		"plain line\r\n" +
		"last [REDACTED]\n"
	red := newRedactor(dummyToken, dummyToken2)

	check := func(t *testing.T, what string, pieces ...string) {
		t.Helper()
		rec := &recorder{}
		w := red.Writer(rec)
		for _, piece := range pieces {
			mustWrite(t, w, piece)
		}
		if err := w.Close(); err != nil {
			t.Fatalf("%s: Close: %v", what, err)
		}
		got := rec.all()
		requireNoLeak(t, what, got, dummyToken, dummyToken2)
		if got != want {
			t.Errorf("%s: output differs from the expected text", what)
		}
		rec.requireWholeLines(t)
	}

	check(t, "one write", text)
	for i := 0; i <= len(text); i++ {
		check(t, fmt.Sprintf("split at %d", i), text[:i], text[i:])
	}
	for i := 0; i < len(text); i += 7 {
		for j := i; j <= len(text); j += 5 {
			check(t, fmt.Sprintf("split at %d and %d", i, j), text[:i], text[i:j], text[j:])
		}
	}
	bytewise := make([]string, len(text))
	for i := range text {
		bytewise[i] = text[i : i+1]
	}
	check(t, "one byte at a time", bytewise...)
}

func TestWriterClose(t *testing.T) {
	red := newRedactor(dummyToken)

	t.Run("flushes an unfinished line", func(t *testing.T) {
		rec := &recorder{}
		w := red.Writer(rec)
		mustWrite(t, w, "done\nunfinished "+dummyToken[:9])
		if got := rec.all(); got != "done\n" {
			t.Errorf("before Close, %d bytes were written; want only the finished line", len(got))
		}
		mustWrite(t, w, dummyToken[9:])
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if got := rec.all(); got != "done\nunfinished [REDACTED]\n" {
			t.Error("Close did not flush the redacted rest as one line")
		}
		requireNoLeak(t, "output", rec.all(), dummyToken)
		rec.requireWholeLines(t)
	})

	t.Run("writes nothing when nothing is left", func(t *testing.T) {
		rec := &recorder{}
		w := red.Writer(rec)
		mustWrite(t, w, "line\n")
		mustWrite(t, w, "")
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if got := rec.all(); got != "line\n" {
			t.Errorf("output has %d bytes, want 5", len(got))
		}
	})

	t.Run("twice, and Write afterwards", func(t *testing.T) {
		rec := &recorder{}
		w := red.Writer(rec)
		mustWrite(t, w, "rest")
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Errorf("second Close: %v", err)
		}
		if n, err := w.Write([]byte("late\n")); n != 0 || !errors.Is(err, os.ErrClosed) {
			t.Errorf("Write after Close = %d, %v; want 0, os.ErrClosed", n, err)
		}
		if got := rec.all(); got != "rest\n" {
			t.Errorf("output has %d bytes, want 5", len(got))
		}
	})
}

func TestWriterLongLines(t *testing.T) {
	red := newRedactor(dummyToken)
	filler := func(n int) string { return strings.Repeat("x", n) }

	t.Run("a line of exactly 64 KiB passes", func(t *testing.T) {
		rec := &recorder{}
		w := red.Writer(rec)
		mustWrite(t, w, filler(maxLine)+"\n")
		if got := rec.all(); got != filler(maxLine)+"\n" {
			t.Errorf("output has %d bytes, want %d", len(got), maxLine+1)
		}
	})

	t.Run("a redacted line of exactly 64 KiB passes", func(t *testing.T) {
		rec := &recorder{}
		w := red.Writer(rec)
		mustWrite(t, w, filler(maxLine-len(dummyToken))+dummyToken+"\n")
		if got := rec.all(); got != filler(maxLine-len(dummyToken))+"[REDACTED]\n" {
			t.Errorf("output has %d bytes", len(got))
		}
	})

	t.Run("a longer line is replaced", func(t *testing.T) {
		rec := &recorder{}
		w := red.Writer(rec)
		mustWrite(t, w, "before\n"+filler(maxLine+1)+"\nafter\n")
		if got := rec.all(); got != "before\n"+droppedLine+"after\n" {
			t.Errorf("output has %d bytes, want the two short lines around the replacement", len(got))
		}
		rec.requireWholeLines(t)
	})

	t.Run("a longer line with values in it leaks nothing", func(t *testing.T) {
		// The value sits at the start, across the limit, and after it.
		long := dummyToken + filler(maxLine-len(dummyToken)-9) + dummyToken + filler(4000) + dummyToken
		for _, chunk := range []int{1 << 20, 4096, 1000, 7} {
			rec := &recorder{}
			w := red.Writer(rec)
			for rest := long + "\nnext " + dummyToken + "\n"; rest != ""; {
				n := min(chunk, len(rest))
				mustWrite(t, w, rest[:n])
				rest = rest[n:]
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			got := rec.all()
			requireNoLeak(t, fmt.Sprintf("output with %d byte writes", chunk), got, dummyToken)
			if got != droppedLine+"next [REDACTED]\n" {
				t.Errorf("with %d byte writes: output has %d bytes, want the replacement and the next line", chunk, len(got))
			}
			rec.requireWholeLines(t)
		}
	})

	t.Run("Close in the middle of a longer line", func(t *testing.T) {
		rec := &recorder{}
		w := red.Writer(rec)
		mustWrite(t, w, filler(maxLine)+dummyToken)
		mustWrite(t, w, " more "+dummyToken)
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if got := rec.all(); got != droppedLine {
			t.Errorf("output has %d bytes, want only the replacement", len(got))
		}
	})
}

func TestWriterConcurrentWrites(t *testing.T) {
	const writers, lines = 16, 200
	rec := &recorder{}
	w := newRedactor(dummyToken).Writer(rec)

	var wg sync.WaitGroup
	for g := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range lines {
				// Whole lines per Write: pieces of lines from different
				// goroutines would be joined in the order they arrive.
				if _, err := fmt.Fprintf(w, "writer %d line %d token %s\n", g, i, dummyToken); err != nil {
					t.Errorf("Write: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
	// Close may race with Write as well.
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = w.Write([]byte("late\n"))
	}()
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	<-done

	got := rec.all()
	requireNoLeak(t, "output", got, dummyToken)
	rec.requireWholeLines(t)
	seen := make(map[string]bool)
	for _, line := range strings.Split(strings.TrimSuffix(got, "\n"), "\n") {
		seen[line] = true
	}
	for g := range writers {
		for i := range lines {
			if !seen[fmt.Sprintf("writer %d line %d token [REDACTED]", g, i)] {
				t.Fatalf("the line %d of writer %d is missing or damaged", i, g)
			}
		}
	}
}

func TestWriterReportsErrorsOfTheUnderlyingWriter(t *testing.T) {
	boom := errors.New("boom")
	rec := &recorder{failNext: boom}
	w := newRedactor(dummyToken).Writer(rec)
	n, err := w.Write([]byte("lost\nkept " + dummyToken + "\nrest"))
	if n != len("lost\nkept "+dummyToken+"\nrest") || !errors.Is(err, boom) {
		t.Errorf("Write = %d, %v; want everything taken and the error of the underlying writer", n, err)
	}
	rec.failNext = boom
	if err := w.Close(); !errors.Is(err, boom) {
		t.Errorf("Close = %v, want the error of the underlying writer", err)
	}
	if got := rec.all(); got != "kept [REDACTED]\n" {
		t.Errorf("output has %d bytes, want only the line between the two failures", len(got))
	}
}

func TestWriterOfRedactorWithoutValues(t *testing.T) {
	for name, red := range map[string]*secret.Redactor{"nil": nil, "zero": {}, "empty": secret.NewRedactor()} {
		rec := &recorder{}
		w := red.Writer(rec)
		mustWrite(t, w, "a line\nand ")
		mustWrite(t, w, "another")
		if err := w.Close(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := rec.all(); got != "a line\nand another\n" {
			t.Errorf("%s Redactor: output has %d bytes, want the two lines", name, len(got))
		}
	}
}
