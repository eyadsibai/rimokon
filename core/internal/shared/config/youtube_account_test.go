package config

import (
	"os"
	"strings"
	"testing"
)

// A TV's youtube_account is the number of an account, or "guest". Anything else is said to be a mistake, with its
// line.
func TestYouTubeAccount(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	read := func(value string) (*Dict, error) {
		return parseTOML("config.toml", "default = 'den'\n[tv.den]\nkind = 'lg'\nhost = '192.0.2.5'\nyoutube_account = "+value+"\n")
	}
	for value, want := range map[string]string{"1": "1", "12": "12", `"guest"`: Guest} {
		s, err := read(value)
		if err != nil {
			t.Errorf("%s: %v", value, err)
			continue
		}
		if got := s.Record(TVPrefix + "den").Value("youtube_account"); got != want {
			t.Errorf("%s is read as %q", value, got)
		}
	}
	for _, value := range []string{"0", "-1", "1.5", "true", `"2"`, `"Guest"`, `"Anna"`, `""`, "[1]"} {
		if _, err := read(value); err == nil || !strings.Contains(err.Error(), "'tv.den.youtube_account'") || !strings.Contains(err.Error(), ":5: ") {
			t.Errorf("%s: %v", value, err)
		}
	}
}

// It's written as it's read: a number, or the word.
func TestYouTubeAccountIsWritten(t *testing.T) {
	tomlHome(t)
	const den = "[tv.den]\nkind = 'lg'\nhost = '192.0.2.5'\n"
	write(t, ConfigFile(), den)
	for _, c := range []struct{ value, line string }{{"2", "youtube_account = 2\n"}, {Guest, "youtube_account = 'guest'\n"}, {"", ""}} {
		if err := SetTVFields("lg", "den", "", Field{"youtube_account", c.value}); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(ConfigFile()); err != nil || string(got) != den+c.line {
			t.Errorf("%q: %v, the settings are %q", c.value, err, got)
		}
	}
	if err := SetTVFields("lg", "den", "", Field{"youtube_account", "Anna"}); err == nil {
		t.Error("it wrote a name")
	}
	if got := tomlFieldDescription("youtube_account", "2"); got != "youtube_account = 2" {
		t.Errorf("for settings that can't be written: %q", got)
	}
}
