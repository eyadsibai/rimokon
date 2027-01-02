//go:build linux || darwin

package scenes

import (
	"os"
	"testing"
)

// beam scenes: what beam <name> would run, in order, with no TV needed
func TestList(t *testing.T) {
	h := newHome(t)
	h.Beam("scenes").Want(0, "", "")
	scene(t, h, "movie", "tv on\n")
	scene(t, h, "bedtime", "tv off\n")
	h.Beam("scenes").Want(0, "bedtime\nmovie\n", "")
	h.With("BEAM_TV=garage").Beam("scenes").Want(0, "bedtime\nmovie\n", "")
	scene(t, h, "Zed", "cast stop\n")
	scene(t, h, ".hidden", "cast stop\n")
	must(t, os.Mkdir(h.Path("config/beam/scenes/folder"), 0o700))
	for link, to := range map[string]string{"another": "folder", "broken": "nowhere", "film": "movie"} {
		must(t, os.Symlink(to, h.Path("config/beam/scenes", link)))
	}
	list := "Zed\nbedtime\nfilm\nmovie\n"
	h.Beam("scenes").Want(0, list, "")
	h.Beam("scenes", "more").Want(2, "", "beam: usage: rimokon scenes\n")
	h.Beam("-t", "garage", "scenes").Want(0, list, "") // a TV that's gone
	h.Beam("kitchen", "scenes").Want(0, list, "")
	h.ConfigTOML("default = 'garage'\n[tv.box]\nkind = 'dlna'\nhost = '127.0.0.9'\n")
	h.Beam("scenes").Want(0, list, "")
	wantRan(t, h)
}

// A scene with a command's name: beam scenes says how to rename it
func TestList_ACommandsName(t *testing.T) {
	h := newHome(t)
	status := scene(t, h, "status", "tv on\n")
	statusWarning := "beam: the scene 'status' has the name of a rimokon command: " +
		"'rimokon status' runs the command instead (the bar's and the Mac app's scene buttons too), and rimokon web and the " +
		"MCP server hide it; rename it: mv " + status + " " + status + "-scene\n"
	h.Beam("scenes").Want(0, "status\n", statusWarning)
	youtube := scene(t, h, "youtube", "cast pause\n")
	must(t, os.Mkdir(h.Path("config/beam/scenes/vol"), 0o700)) // not a scene: a folder
	h.Beam("scenes").Want(0, "status\nyoutube\n", statusWarning+
		"beam: the scene 'youtube' has the name of a rimokon command: 'rimokon youtube' with nothing after it still runs it, "+
		"but rimokon web and the MCP server hide it; rename it: mv "+youtube+" "+youtube+"-scene\n")

}
