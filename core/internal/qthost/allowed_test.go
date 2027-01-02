package qthost

import "testing"

func TestWhatTheWindowsMayRun(t *testing.T) {
	b := &bridge{app: "/usr/share/rimokon/apps/linux", isScene: func(word string) bool { return word == "movie" }}
	for _, argv := range [][]string{
		{"rimokon", "cast", "watch"}, {"rimokon", "-t", "=den", "cast", "play", "--stdin"}, {"rimokon", "status", "--json"}, {"rimokon", "tv", "pipe"},
		{"rimokon", "-t", "=den", "vol", "up"}, {"rimokon", "-t", "=den", "-s", "=office", "mute"}, {"rimokon", "-s", "=office", "sonos", "play"},
		{"rimokon", "movie"}, {"rimokon", "-t", "=den", "movie"}, {"zenity", "--file-selection", "--title=Videos"},
		{"hyprctl", "-j", "--batch", "getoption decoration:rounding ; getoption animations:enabled"},
		{"sh", "/usr/share/rimokon/apps/linux/shot.sh", "Saved"},
	} {
		if !b.allowed(argv) {
			t.Errorf("not allowed: %q", argv)
		}
	}
	for _, argv := range [][]string{
		nil, {""}, {"rimokon"}, {"rimokon", "-t"}, {"rimokon", "-t", "=den"}, {"rimokon", "setup"}, {"rimokon", "-t", "=den", "settings"}, {"rimokon", "agents", "install"},
		{"rimokon", "nothing"}, {"rimokon", "--config", "x", "vol"}, {"/tmp/rimokon", "vol"}, {"beam", "vol"}, {"cast", "watch"},
		{"zenity"}, {"zenity", "--password"}, {"hyprctl", "dispatch", "exec", "x"}, {"hyprctl", "-j", "--batch", "dispatch exec x"},
		{"sh"}, {"sh", "-c", "x"}, {"sh", "/tmp/shot.sh"}, {"sh", "/usr/share/rimokon/apps/linux/../shot.sh"}, {"sh", "/usr/share/rimokon/apps/linux/shell.qml"},
		{"sh", "shot.sh"}, {"env", "A=b", "sh"}, {"curl", "http://example.com"},
	} {
		if b.allowed(argv) {
			t.Errorf("allowed: %q", argv)
		}
	}
}
