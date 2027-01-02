package config

import (
	"errors"
	"fmt"
	"os"
	"testing"
)

func TestInlineCommentsDoNotMakeEscapes(t *testing.T) {
	for _, tc := range []struct {
		line, want string
	}{
		{`RIMOKON_TV=box # C:\Users\me`, "box"},
		{`RIMOKON_TV="a b"#c # C:\Users\me`, "a b#c"},
		{`RIMOKON_TV='a\b'#c # C:\Users\me`, `a\b#c`},
		{"RIMOKON_TV=\t# C:\\Users\\me", ""},
		{`RIMOKON_TV="a # b" # C:\Users\me`, "a # b"},
	} {
		values := map[string]string{}
		if why := plainWhy(tc.line, values); why != "" || values["RIMOKON_TV"] != tc.want {
			t.Errorf("%q read as %q with diagnostic %q, want %q without a diagnostic", tc.line, values["RIMOKON_TV"], why, tc.want)
		}
	}
	for _, line := range []string{`RIMOKON_TV=a\ b # note`, `RIMOKON_TV="a\$b" # note`, `RIMOKON_TV=a#b\c`} {
		if why := plainWhy(line, map[string]string{}); why == "" {
			t.Errorf("%q accepted a backslash escape in the value", line)
		}
	}
}

func TestSuggestedValueRejectsUnsupportedLineEnds(t *testing.T) {
	for _, separator := range lineEnds + "\n" {
		t.Run(fmt.Sprintf("%04x", separator), func(t *testing.T) {
			if _, ok := plainForm("/path" + string(separator) + "/films"); ok {
				t.Error("suggested an unrepresentable value")
			}
			if separator == 0 {
				return // environment variables cannot contain NUL
			}
			t.Setenv("XDG_CACHE_HOME", "/path"+string(separator))
			want := fmt.Sprintf(writeItOut, "RIMOKON_VIDEO_DIRS")
			if why := plainWhy("RIMOKON_VIDEO_DIRS=$XDG_CACHE_HOME/films", map[string]string{}); why != want {
				t.Errorf("got %q, want %q", why, want)
			}
		})
	}
}

func TestPlainPropagatesReadFailures(t *testing.T) {
	for _, learned := range []bool{false, true} {
		t.Run(fmt.Sprintf("learned=%t", learned), func(t *testing.T) {
			sandbox(t)
			if err := Plain(); err != nil {
				t.Fatalf("absent settings files: %v", err)
			}
			path := ConfigFile()
			if learned {
				path = LearnedFile()
			}
			if err := os.MkdirAll(path, 0o700); err != nil {
				t.Fatal(err)
			}
			var unreadable Unreadable
			if err := Plain(); !errors.As(err, &unreadable) || unreadable.Path != path {
				t.Errorf("Plain() with a directory at %q = %v, want Unreadable", path, err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("A=\xff\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			var notText NotUTF8
			if err := Plain(); !errors.As(err, &notText) || notText.Path != path {
				t.Errorf("Plain() with invalid UTF-8 at %q = %v, want NotUTF8", path, err)
			}
		})
	}
}
