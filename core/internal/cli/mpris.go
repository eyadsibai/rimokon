package cli

import (
	"fmt"
	"os"
	"os/exec"
	goruntime "runtime"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/caster"
	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/mpris"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
)

var runMpris = mpris.Run

// rimokon mpris: the media keys (internal/mpris), for the TV rimokon means (-t, RIMOKON_TV) and the
// speaker linked to it. It runs this program for both, and for what's cast.
func (b *rimokon) mpris(args []string) int {
	if goruntime.GOOS != "linux" {
		say(b.stderr, "rimokon mpris needs Linux (MPRIS is a D-Bus interface)")
		b.logErr = "rimokon mpris needs Linux (MPRIS is a D-Bus interface)"
		return 1
	}
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		fmt.Fprint(b.stdout, mpris.Help)
		return 0
	}
	snapshot, err := config.ReadDispatchSettings()
	if err != nil {
		return b.failed(err)
	}
	// What rimokon runs for the TV is told which: a -t given to rimokon goes on to it
	if b.wantTV != "" {
		os.Setenv("RIMOKON_TV", b.wantTV)
	}
	if b.wantSp != "" {
		os.Setenv("RIMOKON_SPEAKER", b.wantSp)
	}
	kind, speaker := config.DefaultKind, false // lg with no TV set up, as tvcommon.tv_brand
	s := snapshot.Values
	tv, err := config.ResolveTV(b.wantTV, s)
	if err == nil && tv != nil && tv.Value("kind") != "" {
		kind = tv.Value("kind")
	}
	if err == nil {
		wantSp := b.wantSp
		if wantSp == "" {
			wantSp = s.Value("RIMOKON_SPEAKER")
		}
		spk, err := config.ResolveSpeaker(wantSp, tv, s, false)
		speaker = err == nil && spk != nil && spk.Value("host") != ""
	}
	rimokon := b.rimokonNow()
	if st, err := os.Stat(rimokon); rimokon == "" || err != nil || st.IsDir() {
		rimokon = lookPath(naming.New)
	}
	about := device.About(kind)
	// What other remotes do to this TV is listened to, unless it's at an address that they don't have
	settings := ""
	if config.OtherAddress(kind) == "" {
		settings = config.ConfigFile()
	}
	own := b.wantTV // (-t)
	if own != "" && tv != nil {
		own = tv.Value("name")
	}
	// A TV's YouTube app says over the internet what it plays: through the proxy of the settings, if they have one
	for _, key := range snapshot.Environment.Keys() {
		if strings.HasSuffix(strings.ToLower(key), "_proxy") {
			os.Setenv(key, snapshot.Environment.Value(key))
		}
	}
	return runMpris(args, mpris.Options{Stdout: b.stdout, Stderr: b.stderr, Rimokon: rimokon, Cast: "cast", Config: settings, TV: own, Speaker: speaker,
		Remote: about.Remote, Asked: about.Remote && !about.NoNetwork,
		Casting: func() device.AppLink { return &caster.Casting{} }, Follow: b.followApp})
}

// lookPath is name's path on the PATH, else name.
func lookPath(name string) string {
	if path, err := exec.LookPath(name); err == nil {
		return path
	}
	return name
}
