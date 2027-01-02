//go:build linux || darwin

package firetv

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/drivers/androidtv/remotev2"
)

// Shell output is either the merged legacy stream or shell_v2 frames carrying
// separate stdout, stderr and a one-byte exit status.
type shellReply struct {
	out, err []byte
	code     byte
}

func output(s string) shellReply  { return shellReply{out: []byte(s)} }
func refusal(s string) shellReply { return shellReply{err: []byte(s + "\n"), code: 1} }
func frame(id byte, data []byte) []byte {
	b := []byte{id}
	b = binary.LittleEndian.AppendUint32(b, uint32(len(data)))
	return append(b, data...)
}
func (r shellReply) wire(v2 bool) []byte {
	if !v2 {
		return slices.Concat(r.out, r.err)
	}
	var out []byte
	if len(r.out) > 0 {
		out = append(out, frame(1, r.out)...)
	}
	if len(r.err) > 0 {
		out = append(out, frame(2, r.err)...)
	}
	return append(out, frame(3, []byte{r.code})...)
}

// splitWords accepts the quoting used by Rimokon's existing Android ADB commands.
// It parses words only. Shell operators and substitutions outside literal
// quotes are refused; the simulator never interprets a shell program.
func splitWords(line string) ([]string, bool) {
	var words []string
	var word strings.Builder
	var quote byte
	started := false
	flush := func() {
		if started {
			words = append(words, word.String())
			word.Reset()
			started = false
		}
	}
	for i := 0; i < len(line); i++ {
		c := line[i]
		if c == 0 || c == '\n' || c == '\r' {
			return nil, false
		}
		if quote != 0 {
			if c == quote {
				quote = 0
				continue
			}
			if quote == '"' && strings.ContainsRune("$`\\", rune(c)) {
				return nil, false
			}
			word.WriteByte(c)
			continue
		}
		switch c {
		case ' ', '\t':
			flush()
		case '\'', '"':
			quote = c
			started = true
		case ';', '&', '|', '<', '>', '$', '`', '\\', '(', ')', '*', '?', '[', ']', '!':
			return nil, false
		default:
			started = true
			word.WriteByte(c)
		}
	}
	if quote != 0 {
		return nil, false
	}
	flush()
	return words, len(words) > 0
}

// The installed packages are made up. What opening them and the keys do is test data, and says nothing about
// a real Fire TV. All operations modify only this in-memory simulated TV.
var packages = []string{"com.amazon.avod", "com.amazon.firetv.youtube", "com.netflix.ninja"}

const leanback = "android.intent.category.LEANBACK_LAUNCHER"

func installed(pkg string) bool   { return pkg == launcher || slices.Contains(packages, pkg) }
func component(pkg string) string { return pkg + "/.Main" }

func (s *Sim) command(line string) shellReply {
	words, ok := splitWords(line)
	if !ok {
		return refusal("unsupported shell command")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st.Commands++
	switch {
	case len(words) == 2 && words[0] == "getprop":
		switch words[1] {
		case "ro.product.manufacturer":
			return output("Amazon\n")
		case "ro.product.model":
			return output("Fire TV\n")
		case "ro.build.version.release":
			return output("9\n")
		}
	case slices.Equal(words, []string{"dumpsys", "power"}):
		state := "Asleep"
		if s.st.Power {
			state = "Awake"
		}
		return output("POWER MANAGER (dumpsys power)\n  mWakefulness=" + state + "\n")
	case slices.Equal(words, []string{"dumpsys", "activity", "activities"}):
		return output("  mResumedActivity: ActivityRecord{fixture u0 " + component(s.st.App) + " t1}\n")
	case slices.Equal(words, []string{"dumpsys", "window", "windows"}):
		return output("  mCurrentFocus=Window{fixture u0 " + component(s.st.App) + "}\n")
	case slices.Equal(words, []string{"dumpsys", "audio"}):
		return output(fmt.Sprintf("- STREAM_MUSIC:\n   Muted: %t\n   Max: %d\n   Current: 2 (speaker): %d\n", s.st.Muted, maxVolume, s.st.Volume))
	case slices.Equal(words, []string{"pm", "list", "packages", "-3"}):
		return output("package:" + strings.Join(packages, "\npackage:") + "\n")
	case slices.Equal(words, []string{"cmd", "package", "query-activities", "--components", "-a", "android.intent.action.MAIN", "-c", leanback}):
		var out strings.Builder
		for _, pkg := range packages {
			fmt.Fprintln(&out, component(pkg))
		}
		return output(out.String())
	case len(words) == 3 && slices.Equal(words[:2], []string{"pm", "path"}):
		if installed(words[2]) {
			return output("package:/data/app/" + words[2] + "/base.apk\n")
		}
		return refusal("Error: package not installed")
	case len(words) >= 3 && slices.Equal(words[:2], []string{"input", "keyevent"}):
		return s.keys(words[2:])
	case len(words) == 3 && slices.Equal(words[:2], []string{"input", "text"}):
		text := strings.ReplaceAll(words[2], "%s", " ")
		if text == "" || strings.ContainsFunc(text, func(r rune) bool { return r < ' ' || r > '~' }) {
			return refusal("Error: input text requires printable ASCII")
		}
		if len(text)+len(s.st.Text) > 65536 {
			return refusal("text too long")
		}
		s.st.Text += text
		return shellReply{}
	case len(words) == 6 && words[0] == "monkey" && words[1] == "-p" && words[3] == "-c" && words[4] == leanback && words[5] == "1":
		if !installed(words[2]) {
			return refusal("Error: no activities found")
		}
		s.launch(words[2], "")
		return output("Events injected: 1\n")
	case len(words) >= 3 && slices.Equal(words[:2], []string{"am", "start"}):
		return s.startApp(words[2:])
	case len(words) == 3 && slices.Equal(words[:2], []string{"am", "force-stop"}):
		if !installed(words[2]) {
			return refusal("Error: package not installed")
		}
		if s.st.App == words[2] {
			s.st.App = launcher
			s.st.VideoURL = ""
		}
		return shellReply{}
	case slices.Equal(words, []string{"screencap", "-p"}):
		// A deterministic, textured fixture makes the PNG larger than one
		// negotiated ADB packet, so screenshots exercise stream flow control.
		frame := image.NewNRGBA(image.Rect(0, 0, 64, 64))
		random := rand.New(rand.NewPCG(1, 2))
		for y := range 64 {
			for x := range 64 {
				v := random.Uint32()
				frame.SetNRGBA(x, y, color.NRGBA{R: byte(v), G: byte(v >> 8), B: byte(v >> 16), A: 255})
			}
		}
		var data bytes.Buffer
		if err := png.Encode(&data, frame); err != nil {
			return refusal("screenshot unavailable")
		}
		return shellReply{out: data.Bytes()}
	}
	return refusal("unsupported shell command")
}

func (s *Sim) keys(words []string) shellReply {
	codes := make([]int, 0, len(words))
	for _, word := range words {
		code, err := strconv.Atoi(word)
		if err != nil {
			named, ok := remotev2.Key(word)
			if !ok {
				return refusal("Error: unknown key code")
			}
			code = int(named)
		}
		if code < 0 || code > 304 {
			return refusal("Error: invalid key code")
		}
		codes = append(codes, code)
	}
	for _, code := range codes {
		s.st.Keys = append(s.st.Keys, code)
		switch code {
		case 3:
			s.st.App = launcher
			s.st.VideoURL = ""
		case 24:
			s.st.Volume = min(maxVolume, s.st.Volume+1)
		case 25:
			s.st.Volume = max(0, s.st.Volume-1)
		case 26:
			s.st.Power = !s.st.Power
		case 164:
			s.st.Muted = !s.st.Muted
		case 223:
			s.st.Power = false
		case 224:
			s.st.Power = true
		}
	}
	return shellReply{}
}

func (s *Sim) launch(pkg, link string) {
	s.st.App = pkg
	s.st.VideoURL = link
	s.st.Launches = append(s.st.Launches, pkg)
}
func (s *Sim) startApp(args []string) shellReply {
	if len(args) == 2 && args[0] == "-n" {
		pkg, activity, ok := strings.Cut(args[1], "/")
		if !ok || !installed(pkg) || (activity != ".Main" && activity != pkg+".Main") {
			return refusal("Error: activity does not exist")
		}
		s.launch(pkg, "")
		return output("Starting: Intent\n")
	}
	// The VIEW intent and explicit package are how a YouTube link is opened. The URL is data only; it is never fetched.
	if len(args) == 6 && args[0] == "-a" && args[1] == "android.intent.action.VIEW" && args[2] == "-d" && args[4] == "-p" && args[5] == youtubeApp {
		u, err := url.Parse(args[3])
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			return refusal("Error: invalid video link")
		}
		s.launch(args[5], args[3])
		return output("Starting: Intent\n")
	}
	return refusal("Error: unsupported launch intent")
}
