//go:build linux || darwin

package firetv

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/androidkeys"
)

// Android's commands, as far as Rimokon uses them. Each says what AOSP's own says in the Android version that the
// TV's Fire OS is made of; README.md has where that was read.

func notFound(name string) reply { return fails(127, "/system/bin/sh: "+name+": not found") }

// android runs one of Android's commands (s.mu held). known is false for one that this TV wasn't taught.
func (s *Sim) android(words []string) (r reply, known bool) {
	is := func(line ...string) bool { return slices.Equal(words, line) }
	begins := func(line ...string) bool { return len(words) > len(line) && slices.Equal(words[:len(line)], line) }
	switch {
	case begins("getprop") && len(words) == 2:
		return s.property(words[1])
	case is("cat", "/proc/uptime"):
		return says(fmt.Sprintf("%.2f 1234.56\n", s.uptime().Seconds())), true
	case is("ip", "addr", "show"):
		return s.addresses(""), true
	case begins("ip", "addr", "show") && len(words) == 4:
		return s.addresses(words[3]), true
	case is("dumpsys", "power"):
		return says("POWER MANAGER (dumpsys power)\n\nPower Manager State:\n  mDirty=0x0\n  mWakefulness=" + s.st.Power +
			"\n  mWakefulnessChanging=false\n  mIsPowered=true\n"), true
	case is("dumpsys", "activity", "activities"):
		return s.activities(), true
	case is("dumpsys", "audio"):
		return s.sound(), true
	case is("dumpsys", "media_session"):
		return s.sessions(), true
	case is("pm", "list", "features"):
		return s.features(), true
	case is("pm", "list", "packages", "-3"):
		return s.packages(false), true
	case begins("pm", "path") && len(words) == 3:
		if a := s.installed(words[2]); a != nil {
			return says("package:/data/app/" + a.Package + "-1/base.apk\n"), true
		}
		return reply{code: 1}, true
	case begins("input", "keyevent"):
		return s.input(words[2:])
	case begins("input", "text") && len(words) == 3:
		return s.typed(words[2]), true
	case begins("am", "force-stop") && len(words) == 3:
		if s.st.App == words[2] {
			s.show(launcher, "")
		}
		if p := s.st.Playing; p != nil && p.Package == words[2] {
			s.st.Playing = nil
		}
		return reply{}, true // (it says nothing of an app that isn't there)
	case begins("am", "start"):
		return s.start(words[2:])
	case begins("monkey"):
		return s.monkey(words[1:])
	case begins("media", "volume"):
		if s.st.FireOS != 7 {
			// Android 5 and 7 have no such command, and 10 and later have cmd's
			return fails(1, "Error: unknown command 'volume'"), true
		}
		return s.setSound(words[2:])
	case begins("media", "dispatch") && len(words) == 3 && s.st.FireOS < 8:
		return s.dispatch(words[2])
	case begins("cmd"):
		return s.cmd(words[1:])
	case is("screencap", "-p"):
		if s.st.NoPicture {
			return fails(1, "error opening device: the simulated TV has no picture"), true
		}
		return says(picture()), true
	}
	return notFound(words[0]), false
}

// cmd is Android's way to a service's own commands. Android 5 has none.
func (s *Sim) cmd(words []string) (r reply, known bool) {
	if s.st.FireOS == 5 {
		return notFound("cmd"), true
	}
	switch {
	case len(words) > 2 && words[0] == "package" && words[1] == "query-activities":
		return s.query(words[2:])
	case len(words) > 1 && words[0] == "media_session":
		switch {
		case s.st.FireOS < 8:
			return says("No shell command implementation.\n"), true
		case words[1] == "volume":
			return s.setSound(words[2:])
		case words[1] == "dispatch" && len(words) == 3:
			return s.dispatch(words[2])
		}
	}
	return fails(255, "Unknown command: "+strings.Join(words, " ")), false
}

func (s *Sim) property(name string) (r reply, known bool) {
	maker := "Amazon"
	if !s.st.FireTV {
		maker = "Example"
	}
	v, known := map[string]string{
		"ro.product.manufacturer": maker, "ro.product.model": s.st.model(),
		"ro.build.version.release": android[s.st.FireOS], "ro.build.version.sdk": api[s.st.FireOS], "ro.serialno": s.st.Serial,
	}[name]
	return says(v + "\n"), known
}

// addresses is one interface's ("": each one's), as iproute2 writes it. The simulated TV is on Wi-Fi, and has a
// socket for a cable too.
func (s *Sim) addresses(name string) reply {
	const forever = "       valid_lft forever preferred_lft forever\n"
	all := []struct{ name, text string }{
		{"lo", "1: lo: <LOOPBACK,UP,LOWER_UP> mtu 65536 qdisc noqueue state UNKNOWN group default qlen 1000\n" +
			"    link/loopback 00:00:00:00:00:00 brd 00:00:00:00:00:00\n    inet 127.0.0.1/8 scope host lo\n" + forever},
		{"eth0", "2: eth0: <NO-CARRIER,BROADCAST,MULTICAST,UP> mtu 1500 qdisc mq state DOWN group default qlen 1000\n" +
			"    link/ether 02:00:00:00:00:e0 brd ff:ff:ff:ff:ff:ff\n"},
		{"wlan0", "3: wlan0: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500 qdisc mq state UP group default qlen 1000\n" +
			"    link/ether " + s.st.MAC + " brd ff:ff:ff:ff:ff:ff\n    inet " + s.Host() + "/24 brd 192.0.2.255 scope global wlan0\n" + forever},
	}
	out := ""
	for _, i := range all {
		if name == "" || name == i.name {
			out += i.text
		}
	}
	if out == "" {
		return fails(1, `Device "`+name+`" does not exist.`)
	}
	return says(out)
}

func (s *Sim) features() reply {
	out := "feature:reqGlEsVersion=0x30002\nfeature:android.hardware.audio.output\nfeature:android.software.leanback\n"
	if s.st.FireTV {
		out += "feature:amazon.hardware.fire_tv\n"
	}
	return says(out)
}

// ---------- apps ----------

func (s *Sim) installed(pkg string) *App {
	if pkg == launcher {
		return &App{Package: launcher, Activity: ".ui.HomeActivity_vNext", System: true}
	}
	for i := range s.st.Apps {
		if s.st.Apps[i].Package == pkg {
			return &s.st.Apps[i]
		}
	}
	return nil
}

func (a *App) component() string { return a.Package + "/" + a.Activity }

func (s *Sim) packages(system bool) reply {
	var out strings.Builder
	for _, a := range s.st.Apps {
		if system || !a.System {
			out.WriteString("package:" + a.Package + "\n")
		}
	}
	return says(out.String())
}

// query is `cmd package query-activities` for a launcher entry.
func (s *Sim) query(args []string) (r reply, known bool) {
	f, rest := flags(args, "-a", "-c", "-p")
	if !slices.Equal(rest, []string{"--components"}) || f["-a"] != "android.intent.action.MAIN" || f["-c"] == "" {
		return fails(255, "Unknown option"), false
	}
	var out strings.Builder
	for _, a := range s.st.Apps {
		if slices.Contains(a.Categories, f["-c"]) && (f["-p"] == "" || f["-p"] == a.Package) {
			out.WriteString(a.component() + "\n")
		}
	}
	if out.Len() == 0 {
		return says("No activities found\n"), true
	}
	return says(out.String()), true
}

// flags are options with a value each (by name), and the words that are neither.
func flags(args []string, names ...string) (map[string]string, []string) {
	got := map[string]string{}
	var rest []string
	for i := 0; i < len(args); i++ {
		if slices.Contains(names, args[i]) && i+1 < len(args) {
			got[args[i]] = args[i+1]
			i++
			continue
		}
		rest = append(rest, args[i])
	}
	return got, rest
}

// monkey opens an app at its launcher entry. It also makes up key presses, of which one was asked for: without
// --pct-syskeys 0 it stops, as a Fire TV has none of the system's keys.
func (s *Sim) monkey(args []string) (r reply, known bool) {
	f, rest := flags(args, "-p", "-c", "--pct-syskeys")
	if f["-p"] == "" || f["-c"] == "" || !slices.Equal(rest, []string{"1"}) {
		return fails(1, "** Error: Unknown option"), false
	}
	if f["--pct-syskeys"] != "0" {
		return fails(251, "** SYS_KEYS has no physical keys but with factor 2.0%."), true
	}
	a := s.installed(f["-p"])
	if a == nil || !slices.Contains(a.Categories, f["-c"]) {
		return reply{out: "** No activities found to run, monkey aborted.\n", code: 252}, true
	}
	s.show(a.Package, "")
	s.st.Launches = append(s.st.Launches, a.Package)
	return says("Events injected: 1\n## Network stats: elapsed time=41ms (0ms mobile, 0ms wifi, 41ms not connected)\n"), true
}

// start opens a link in one app, which is how YouTube gets a video. The link is never fetched.
func (s *Sim) start(args []string) (r reply, known bool) {
	f, rest := flags(args, "-a", "-d", "-p")
	link, err := url.Parse(f["-d"])
	if len(rest) > 0 || f["-a"] != "android.intent.action.VIEW" || f["-p"] == "" || err != nil || link.Host == "" {
		return fails(1, "Error: Bad component name"), false
	}
	starting := "Starting: Intent { act=android.intent.action.VIEW dat=" + link.Scheme + "://" + link.Host + "/... pkg=" + f["-p"] + " }\n"
	if f["-p"] != YouTube || s.installed(YouTube) == nil {
		return reply{out: starting, err: "Error: Activity not started, unable to resolve Intent { act=android.intent.action.VIEW " +
			"dat=" + f["-d"] + " flg=0x10000000 pkg=" + f["-p"] + " }\n", code: map[bool]int{true: 1}[s.st.FireOS > 7]}, true
	}
	s.show(YouTube, f["-d"])
	s.st.Launches = append(s.st.Launches, YouTube)
	return says(starting), true
}

// show puts an app on the screen. One that isn't the one playing stops what plays.
func (s *Sim) show(pkg, link string) {
	s.st.App, s.st.VideoURL = pkg, link
	if p := s.st.Playing; p != nil && p.Package != pkg {
		s.st.Playing = nil
	}
}

// activities is where the app on screen is. Nothing is resumed while the TV sleeps.
func (s *Sim) activities() reply {
	app := launcher + "/.ui.HomeActivity_vNext"
	if a := s.installed(s.st.App); a != nil {
		app = a.component()
	}
	name := "mResumedActivity"
	indent := "    "
	if s.st.FireOS >= 8 {
		name, indent = "ResumedActivity", "  "
	}
	out := "ACTIVITY MANAGER ACTIVITIES (dumpsys activity activities)\nDisplay #0 (activities from top to bottom):\n" +
		"  Stack #1:\n    mLastPausedActivity: ActivityRecord{35dbb2a u0 org.example.before/.Main t2719}\n"
	if s.awake() {
		out += indent + name + ": ActivityRecord{1f2e3d4 u0 " + app + " t2720}\n"
	}
	return says(out)
}

// ---------- keys and text ----------

func (s *Sim) input(args []string) (r reply, known bool) {
	if args[0] == "--longpress" {
		args = args[1:]
	}
	var codes []int
	for _, a := range args {
		code, err := strconv.Atoi(a)
		if err != nil {
			named, ok := androidkeys.Code(a)
			if !ok {
				return fails(1, "Error: Invalid arguments for command: keyevent"), false
			}
			code = named
		}
		if code < 1 || code > 304 {
			return fails(1, "Error: Invalid arguments for command: keyevent"), false
		}
		codes = append(codes, code)
	}
	for _, code := range codes {
		s.st.Keys = append(s.st.Keys, code)
		if !slices.Contains(s.st.Ignores, code) {
			s.press(code)
		}
	}
	return reply{}, len(codes) > 0
}

func (s *Sim) awake() bool { return s.st.Power == "Awake" || s.st.Power == "Dreaming" }

// press does what a key does. A TV that sleeps hears only those that wake it, and a screensaver takes any other.
func (s *Sim) press(code int) {
	switch code {
	case 224: // WAKEUP
		s.st.Power = "Awake"
		return
	case 223: // SLEEP
		s.st.Power = "Asleep"
		return
	case 26: // POWER
		s.st.Power = map[bool]string{true: "Asleep", false: "Awake"}[s.awake()]
		return
	}
	if s.st.Power != "Awake" {
		if s.st.Power == "Dreaming" {
			s.st.Power = "Awake"
		}
		return
	}
	switch code {
	case 3: // HOME, with which a stick also turns its TV on over HDMI-CEC
		s.show(launcher, "")
		s.st.OtherOn = true
	case 24:
		s.louder(1)
	case 25:
		s.louder(-1)
	case 164:
		s.st.Muted = !s.st.Muted
	case 67: // DEL
		if n := len(s.st.Text); n > 0 {
			s.st.Text = s.st.Text[:n-1]
		}
	default:
		if verb, ok := mediaKeys[code]; ok {
			s.media(verb)
		}
	}
}

// typed is `input text`, which reads %s as a space and can't type past ASCII.
func (s *Sim) typed(text string) reply {
	text = strings.ReplaceAll(text, "%s", " ")
	if strings.ContainsFunc(text, func(r rune) bool { return r < ' ' || r > '~' }) {
		return fails(1, "Exception occurred while executing: java.lang.NullPointerException: Attempt to get length of null array")
	}
	if s.st.Power == "Awake" {
		s.st.Text += text
	}
	return reply{}
}

// ---------- the screen ----------

// picture is always the same, and large enough to come in several messages.
var picture = sync.OnceValue(func() string {
	frame := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	random := rand.New(rand.NewPCG(1, 2))
	for y := range 64 {
		for x := range 64 {
			v := random.Uint32()
			frame.SetNRGBA(x, y, color.NRGBA{R: byte(v), G: byte(v >> 8), B: byte(v >> 16), A: 255})
		}
	}
	var data bytes.Buffer
	png.Encode(&data, frame)
	return data.String()
})

var started = time.Now()

// uptime is how long the TV has been on: long, and the same clock that its media sessions count in.
func (s *Sim) uptime() time.Duration { return 30*time.Hour + time.Since(started) }
