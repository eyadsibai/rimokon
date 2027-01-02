//go:build linux || darwin

package apps

import (
	"os"
	"testing"
)

// The scene runs the app and video listings and a YouTube search through the
// installed rimokon. These commands used to need a sufficiently new sibling core.
func TestScene_AppsVideosAndSearch(t *testing.T) {
	t.Parallel()
	h := searcher(t, "")
	h.ConfigTOML("default = 'box'\napps = ['Netflix']\n[tv.box]\nkind = 'dlna'\nhost = '" + (boxHost) + "'\n")
	must(t, os.Mkdir(h.Path("config", "rimokon", "scenes"), 0o700))
	h.File("config/rimokon/scenes/movie", "apps\nvideos\nyoutube search cats\n", 0o600)
	h.Rimokon("movie").Want(0, "> rimokon apps\nfavourites (apps) on box (dlna)\n"+
		"  --  Netflix          this TV is for casting only\n"+
		"> rimokon videos\n[]\n> rimokon youtube search cats\n"+found, "")
	if args, input := ytGot(t, h); args != ytArgs || input != "ytsearch15:cats\n" {
		t.Errorf("scene's YouTube search: yt-dlp got %q and stdin %q", args, input)
	}
}
