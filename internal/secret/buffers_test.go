package secret

import (
	"strings"
	"testing"
)

// The two buffers that take the output of op. They are tested from inside the
// package because nothing else shows which bytes were kept.

func TestHeadBuffer(t *testing.T) {
	write := func(b *headBuffer, pieces ...string) {
		t.Helper()
		for _, piece := range pieces {
			if n, err := b.Write([]byte(piece)); n != len(piece) || err != nil {
				t.Fatalf("Write = %d, %v; want %d, nil", n, err, len(piece))
			}
		}
	}

	b := &headBuffer{limit: 10}
	write(b, "01234", "", "56789")
	if string(b.buf) != "0123456789" || b.overflow {
		t.Errorf("at the limit: buf = %q, overflow = %v", b.buf, b.overflow)
	}
	write(b, "x")
	if !b.overflow || len(b.buf) != 0 {
		t.Errorf("one byte over the limit: %d bytes kept, overflow = %v; want nothing kept", len(b.buf), b.overflow)
	}
	write(b, "more", "and more")
	if !b.overflow || len(b.buf) != 0 {
		t.Errorf("after the overflow: %d bytes kept, overflow = %v", len(b.buf), b.overflow)
	}

	b = &headBuffer{limit: 10}
	write(b, "0123456789ab")
	if !b.overflow || len(b.buf) != 0 {
		t.Errorf("one write over the limit: %d bytes kept, overflow = %v", len(b.buf), b.overflow)
	}
}

func TestTailBuffer(t *testing.T) {
	tests := []struct {
		pieces []string
		want   string
	}{
		{nil, ""},
		{[]string{"abc"}, "abc"},
		{[]string{"0123456789"}, "0123456789"},
		{[]string{"0123456789a"}, "123456789a"},
		{[]string{"01234", "56789"}, "0123456789"},
		{[]string{"01234", "56789", "a"}, "123456789a"},
		{[]string{"01234", "56789abcdefghij"}, "abcdefghij"},
		{[]string{"0123456789", "abcdefghijklmnopqrstuvwxyz"}, "qrstuvwxyz"},
		{[]string{"0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "a", "b"}, "23456789ab"},
		{[]string{"0123456", "", "789ab"}, "23456789ab"},
	}
	for _, tt := range tests {
		b := &tailBuffer{limit: 10}
		for _, piece := range tt.pieces {
			if n, err := b.Write([]byte(piece)); n != len(piece) || err != nil {
				t.Fatalf("Write = %d, %v; want %d, nil", n, err, len(piece))
			}
		}
		if string(b.buf) != tt.want {
			t.Errorf("after %q: kept %q, want %q", tt.pieces, b.buf, tt.want)
		}
	}
}

func TestDetailFromStderr(t *testing.T) {
	tests := []struct {
		name   string
		stderr string
		want   string
	}{
		{"empty", "", ""},
		{"one line", "[ERROR] 2026/11/28 07:00:00 something\n", "[ERROR] 2026/11/28 07:00:00 something"},
		{"last of several", "a\nb\nc\n", "c"},
		{"no line break at the end", "a\nb", "b"},
		{"blank lines at the end", "a\n \n\t\n\n", "a"},
		{"carriage return", "a\r\nb\r\n", "b"},
		{"control characters", "x\x00y\x07z\x1b[1m\x7f\u0085\u009b!", "x y z [1m   !"},
		{"tab between words", "bad\tthing\n", "bad thing"},
		{"only control characters", "kept\n\x1b\x00\n", "kept"},
		{"spaces around", "   padded   \n", "padded"},
		{"not UTF-8", "bad \xff\xfe bytes\n", "bad � bytes"},
		{"exactly 300 characters", strings.Repeat("a", 300) + "\n", strings.Repeat("a", 300)},
		{"301 characters", strings.Repeat("a", 301) + "\n", strings.Repeat("a", 300)},
		{"characters, not bytes", strings.Repeat("語", 400), strings.Repeat("語", 300)},
	}
	for _, tt := range tests {
		if got := detailFromStderr([]byte(tt.stderr)); got != tt.want {
			t.Errorf("%s: detail = %q, want %q", tt.name, got, tt.want)
		}
	}
}
