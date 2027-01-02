//go:build linux || darwin

package lg

import (
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/installhint"
)

func TestMissingLGTools(t *testing.T) {
	h := newTV(t)
	peek := "rimokon: peek needs mpv to show the TV's screen (" + installhint.MPV.Hint() + ")\n"
	h.Rimokon("peek").Want(1, "", peek)
	h.Rimokon("tv", "peek").Want(1, "", peek)
	search := "YouTube search needs yt-dlp (" + installhint.YTDLP.Hint() + ")\n"
	h.Rimokon("youtube", "search", "rain").Want(1, "", "rimokon: "+search)
	h.Rimokon("tv", "ytsearch", "cats").Want(1, "", "rimokon: "+search)
	h.Rimokon("tv", "devmode", "gui").Want(1, "", "rimokon: webos-dev-manager isn't installed. "+installhint.WebOSDevManager.Hint()+"\n")
}
