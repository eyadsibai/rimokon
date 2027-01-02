package textfmt

import (
	"fmt"
	"net"
	"os"
	"runtime"
	"syscall"
	"testing"
)

func TestDecodeIgnore(t *testing.T) {
	for in, want := range map[string]string{"ok": "ok", "a\xe2\x82b": "ab", "\xff\xfeA\xed\xa0\x80": "A", "\xc3\xa9": "\u00e9"} {
		if got := DecodeIgnore([]byte(in)); got != want {
			t.Errorf("DecodeIgnore(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDigitValue(t *testing.T) {
	for r, want := range map[rune]int{'0': 0, '9': 9, '\u0665': 5, '\u0966': 0, '\U0001D7D9': 1, 'a': -1, '\u00b2': -1} {
		if got := DigitValue(r); got != want {
			t.Errorf("DigitValue(%q) = %d, want %d", r, got, want)
		}
	}
}

// An errno, even ETIMEDOUT, and a failed lookup, even one that timed out, are named as
// Python names them; only a deadline is "timed out".
func TestOSErrorTimeouts(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{&net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.ETIMEDOUT)},
			fmt.Sprintf("[Errno %d] %s", int(syscall.ETIMEDOUT), Strerror(syscall.ETIMEDOUT))},
		{&net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)},
			fmt.Sprintf("[Errno %d] %s", int(syscall.ECONNREFUSED), Strerror(syscall.ECONNREFUSED))},
		{&net.OpError{Op: "read", Err: os.ErrDeadlineExceeded}, "timed out"},
	}
	if runtime.GOOS != "darwin" {
		cases = append(cases, struct {
			err  error
			want string
		}{&net.DNSError{IsTimeout: true}, "[Errno -3] Temporary failure in name resolution"})
	}
	for _, c := range cases {
		if got, ok := OSError(c.err); !ok || got != c.want {
			t.Errorf("%v: %q, %v; want %q", c.err, got, ok, c.want)
		}
	}
}

func TestDecodeReplace(t *testing.T) {
	// as Python's errors="replace": one U+FFFD for each bad byte, or for the start of a
	// character that's cut short
	for in, want := range map[string]string{"a\xffb": "a\ufffdb", "\xe2\x82": "\ufffd", "\xe2\x82x": "\ufffdx",
		"\xf0\x9f\x98": "\ufffd", "\xed\xa0\x80": "\ufffd\ufffd\ufffd", "\xc0\xaf": "\ufffd\ufffd",
		"\xe0\x80\x80": "\ufffd\ufffd\ufffd", "\xf4\x90\x80\x80": "\ufffd\ufffd\ufffd\ufffd", "\xc3\xa9\x80": "\u00e9\ufffd"} {
		if got := DecodeReplace([]byte(in)); got != want {
			t.Errorf("DecodeReplace(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPrintable(t *testing.T) {
	for in, want := range map[string]string{"plain": "plain", " a\n\t b\u2028c\u0085d\u00a0e\u200b ": "a b c d e",
		"\x1b]0;x\x07": "]0;x", "": "", "a \x1b b": "a  b", "日本 é": "日本 é"} {
		if got := Printable(in); got != want {
			t.Errorf("Printable(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPrintableLinesKeepsLinesAndSpaces(t *testing.T) {
	const in = "  a\x1b[2J\u009bb\r\n\tc\u00a0\u202ed  "
	if got, want := PrintableLines(in), "  a[2Jb\n\tc d  "; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	const cut = "a\xc2\x1b\x9b2J" // without its ESC, what's left mustn't be U+009B
	for _, got := range []string{PrintableLines(cut), OneLine(cut), Printable(cut)} {
		if got != "a\ufffd\ufffd2J" {
			t.Errorf("%+q", got)
		}
	}
	if got, want := OneLine(in), "  a[2Jb  c d  "; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestASCIILowerPreservesOtherBytes(t *testing.T) {
	if got := ASCIILower("AİΣZ\xff"); got != "aİΣz\xff" {
		t.Fatalf("got %q", got)
	}
}

// Head cuts after n characters, not bytes; a byte that isn't UTF-8 counts as one.
func TestHead(t *testing.T) {
	for _, c := range []struct {
		s    string
		n    int
		want string
	}{
		{"", 0, ""}, {"", 3, ""}, {"abc", 0, ""}, {"abc", 2, "ab"}, {"abc", 3, "abc"}, {"abc", 4, "abc"},
		{"h\u00e9llo", 2, "h\u00e9"},                                // é in one character
		{"he\u0301llo", 2, "he"},                                    // and in two: the accent goes
		{"\u062a\u0644\u0641\u0627\u0632", 3, "\u062a\u0644\u0641"}, // Arabic
		{"\U0001F4FA tv", 1, "\U0001F4FA"},
		{"a\xff\xfeb", 2, "a\xff"}, {"a\xe2\x82", 2, "a\xe2"},
	} {
		if got := Head(c.s, c.n); got != c.want {
			t.Errorf("Head(%q, %d) = %q, want %q", c.s, c.n, got, c.want)
		}
	}
}

// What counts as a letter, digit or _ in an address and in an app's id: any script's, and
// numbers that aren't digits; not a mark that goes on a letter, nor a symbol.
func TestIsWordChar(t *testing.T) {
	for r, want := range map[rune]bool{
		'a': true, 'Z': true, '0': true, '9': true, '_': true,
		'\u00e9':     true,  // é
		'\u0130':     true,  // İ
		'\u062a':     true,  // Arabic teh
		'\u0640':     true,  // Arabic tatweel, a letter that only lengthens
		'\u0665':     true,  // Arabic five
		'\u06f5':     true,  // Persian five
		'\u4e2d':     true,  // Chinese
		'\u00b2':     true,  // superscript two
		'\u00bd':     true,  // one half
		'\u2167':     true,  // Roman eight
		'\U0001D7D9': true,  // a mathematical one
		'\u0301':     false, // combining acute accent
		'\u064e':     false, // Arabic fatha
		'\u0903':     false, // Devanagari visarga, a mark with a width
		'\u200c':     false, // zero width non-joiner
		'\u203f':     false, // an underscore's look-alike
		'-':          false, '.': false, ' ': false, '$': false, '+': false, '@': false, 0: false,
		'\u20ac':     false, // euro
		'\u060c':     false, // Arabic comma
		'\U0001F4FA': false, // television
		'\ufffd':     false, // what isn't UTF-8
	} {
		if got := IsWordChar(r); got != want {
			t.Errorf("IsWordChar(%U) = %v, want %v", r, got, want)
		}
	}
}
