package web

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/remotecontrol"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
	"github.com/eyadsibai/rimokon/core/internal/shared/weburl"
	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
)

// What the page and the extension may have Rimokon do. Each action takes the request's JSON, checks
// all of it, and runs one command made here: what's private (a link, a search, typed text) goes on
// the command's stdin, never in its line, which any program on this computer can read.

// badRequest is a request that's refused, with the reason to show.
type badRequest string

func (e badRequest) Error() string { return string(e) }

// answer is how an action went: data for the page, or why it failed.
type answer struct {
	ok   bool
	msg  string
	data any
}

var actions = map[string]func(*Rimokon, object) (answer, error){
	"inputs": (*Rimokon).inputs, "group": (*Rimokon).group,
	"status": func(b *Rimokon, _ object) (answer, error) { return answer{ok: true, data: b.status()}, nil },
	"power":  (*Rimokon).power, "sleep": (*Rimokon).sleep, "key": (*Rimokon).key, "media": (*Rimokon).media,
	"hold": (*Rimokon).hold, "holding": (*Rimokon).stillHeld, "release": (*Rimokon).release,
	"volume": (*Rimokon).volume, "app": (*Rimokon).app, "show": (*Rimokon).show, "scene": (*Rimokon).scene, "use": (*Rimokon).use,
	"type": (*Rimokon).typeText, "search": (*Rimokon).search, "tvsearch": (*Rimokon).tvSearch,
	"youtube": (*Rimokon).youtube, "link": (*Rimokon).link, "speakers": (*Rimokon).speakers, "cast": (*Rimokon).cast, "move": (*Rimokon).move,
	"present": (*Rimokon).present, "video": (*Rimokon).jumpVideo,
}

// routes are the paths there are, the only ones Rimokon's log names.
var routes = func() map[string]bool {
	r := map[string]bool{"/": true, "/simple": true, "/send": true, "/cast": true, "/tvs": true, "/icon.svg": true,
		"/manifest.webmanifest": true, "/api/log": true,
		"/fonts/latin-500": true, "/fonts/latin-800": true, "/fonts/arabic": true}
	for name := range actions {
		r["/api/"+name] = true
	}
	for _, path := range []string{"/guest", "/guest/simple", "/guest/owner"} {
		r[path] = true
	}
	for name := range guestCan {
		r["/guest/api/"+name] = true
	}
	return r
}()

var (
	keys = map[string]string{"up": "UP", "down": "DOWN", "left": "LEFT", "right": "RIGHT", "ok": "ENTER",
		"back": "BACK", "home": "HOME", "menu": "MENU", "info": "INFO", "mute": "MUTE"}
	mediaCmds = []string{"play", "pause", "stop", "ff", "rew"}
	castCmds  = []string{"pause", "resume", "toggle", "next", "prev", "stop", "resync"}

	nameRe      = lazy.Pattern(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	youtubeLink = lazy.Pattern(`(?i)^https?://([\w-]+\.)*(youtube\.com|youtu\.be)/`)
)

const (
	linkMax  = 2000
	timesMax = 50        // presses of a volume key at once
	startMax = 24 * 3600 // seconds: a start past a day is a mistake, not a video

	youtubeTimeout = youtube.Most + 20*time.Second // the command gives up first, and says why
	castTimeout    = 60 * time.Second
	moveTimeout    = 240 * time.Second              // YouTube opens there, then it's waited for until it plays
	sceneTimeout   = 120*time.Second + youtube.Most // one of its lines may be a video
)

// ran is the answer of a command that has nothing to show when it worked.
func ran(ok bool, msg string) (answer, error) { return answer{ok: ok, msg: msg}, nil }

// warned begins what a command says that did its work, but not all that it was asked for.
const warned = "warning: "

// warnings are those lines of a command's stderr, without the program's name.
func warnings(errs string) (all string) {
	for _, line := range textfmt.SplitLines(errs) {
		if _, of, is := strings.Cut(line, ": "+warned); is {
			all += warned + of + "\n"
		}
	}
	return all
}

// unwarned is what a command said that did its work, and apart from it what it warned of.
func unwarned(msg string) (said, of string) {
	said, of, _ = strings.Cut("\n"+msg, "\n"+warned)
	return strings.TrimPrefix(said, "\n"), strings.ReplaceAll(of, "\n"+warned, "\n")
}

// opened is ran for a command that opens an app. Its warnings are shown, though the app is open: its startup volume
// couldn't be set, say (#789).
func opened(ok bool, msg string) (answer, error) {
	a := answer{ok: ok, msg: msg}
	if _, of := unwarned(msg); ok && of != "" {
		a.data = of
	}
	return a, nil
}

// lastWords is the last line of what a command said, and what it warned of.
func lastWords(msg string) string {
	said, of := unwarned(msg)
	return textfmt.Strip(said[strings.LastIndexByte(said, '\n')+1:] + "\n" + of)
}

// word is a text field of the request, or "" when it's anything else.
func word(body object, name string) string {
	s, _ := body[name].(string)
	return s
}

// line is text to type or search for: one line, with no control characters.
func line(v any, limit int) (string, error) {
	s, _ := v.(string)
	if textfmt.Strip(s) == "" || len([]rune(s)) > limit {
		return "", badRequest(fmt.Sprintf("text must be 1 to %d characters", limit))
	}
	if textfmt.HasControls(s) {
		return "", badRequest("text can't contain control characters")
	}
	return s, nil
}

// everywhere says whether a request asks for every TV at once ("all": true, never with "tv").
func (b *Rimokon) everywhere(body object) (bool, error) {
	v, given := body["all"]
	all, ok := v.(bool)
	switch {
	case given && !ok:
		return false, badRequest("all must be true or false")
	case all && body["tv"] != nil && body["tv"] != "":
		return false, badRequest("all or tv, not both")
	}
	return all, nil
}

// pinned is what's said to a request for another TV than the one rimokon web is for.
func (b *Rimokon) pinned() error {
	return badRequest("this rimokon web is pinned to " + b.TV + " (rimokon -t)")
}

func (b *Rimokon) power(body object) (answer, error) {
	on, ok := body["on"].(bool)
	if !ok {
		return answer{}, badRequest("power needs on: true or false")
	}
	defer b.beginChange()()
	how := "off"
	if on {
		how = "on"
	}
	return ran(b.rimokon(60*time.Second, "", "tv", how))
}

// sleep cancels the sleep timer, which the page shows.
func (b *Rimokon) sleep(body object) (answer, error) {
	if body["cancel"] != true {
		return answer{}, badRequest("sleep takes cancel: true")
	}
	b.forgetStatus()
	return ran(b.rimokon(usual, "", "tv", "off", "--cancel"))
}

func (b *Rimokon) key(body object) (answer, error) {
	key := keys[word(body, "key")]
	if key == "" {
		return answer{}, badRequest("unknown key")
	}
	return b.inTurn(&b.keys, body, false, func(t turn) answer { return b.press(key, t) })
}

// press presses a key once, in its turn.
func (b *Rimokon) press(key string, t turn) answer {
	if changesScreen(key) {
		defer b.beginChange()()
	}
	how, why := b.sendPipe("key "+key, t)
	if how == noPipe {
		return b.pressCommand(t, 1, "tv", "key", key)
	}
	return answer{ok: how == sent, msg: why}
}

// changesScreen says whether the key may bring another app to the TV's screen.
func changesScreen(key string) bool {
	return key == "HOME" || key == "BACK" || key == "MENU" || key == "ENTER"
}

func (b *Rimokon) media(body object) (answer, error) {
	cmd := word(body, "cmd")
	if !slices.Contains(mediaCmds, cmd) {
		return answer{}, badRequest("unknown media command")
	}
	return b.inTurn(&b.keys, body, false, func(t turn) answer {
		b.letGo(t, "") // (this isn't for the pipe, which would do it)
		if _, stamped := body["source"]; stamped {
			s, err := b.destination(body, remotecontrol.Action(cmd))
			if err != nil || s.Route != "speaker" || cmd != "play" && cmd != "pause" {
				return answer{msg: controlsChanged}
			}
			defer b.forgetStatus()
			return b.pressCommand(t, 1, "-s", "="+s.Target, "sonos", cmd)
		}
		return b.pressCommand(t, 1, "tv", cmd)
	})
}

func (b *Rimokon) volume(body object) (answer, error) {
	var args []string
	times := 1
	if mute, given := body["mute"]; given {
		switch mute {
		case true:
			args = []string{"mute"}
		case false:
			args = []string{"unmute"}
		default:
			return answer{}, badRequest("mute must be true or false")
		}
	} else if step := word(body, "step"); step == "up" || step == "down" {
		args = []string{"vol", step}
		if n, given := body["times"]; given { // the page waited with several presses
			n, _ := n.(json.Number)
			var err error
			if times, err = strconv.Atoi(string(n)); err != nil || times < 1 || times > timesMax {
				return answer{}, badRequest(fmt.Sprintf("times must be 1 to %d", timesMax))
			}
		}
	} else {
		return answer{}, badRequest("volume needs step: up|down or mute: true|false")
	}
	return b.inTurn(&b.levels, body, false, func(t turn) answer {
		if _, stamped := body["source"]; stamped {
			action := remotecontrol.Action(args[0])
			if args[0] == "vol" {
				action = remotecontrol.Action("volume_" + args[1])
			}
			selected, err := b.destination(body, action)
			if err != nil || selected.Route != "speaker" {
				return answer{msg: controlsChanged}
			}
			args = append([]string{"-s", "=" + selected.Target}, args...)
		}
		defer b.forgetStatus()
		return b.pressCommand(t, times, args...)
	})
}

// app opens one of the apps that the page has a button for.
func (b *Rimokon) app(body object) (answer, error) {
	id := word(body, "app")
	b.mu.Lock()
	known := slices.ContainsFunc(b.apps, func(a button) bool { return a.ID == id })
	b.mu.Unlock()
	if !known || id == "" {
		return answer{}, badRequest("unknown app")
	}
	defer b.beginChange()()
	return opened(b.rimokon(device.AppLaunchWait, "", "tv", "app", id))
}

// show accepts only a button the owner sees. Pin its room even if the
// current TV changes between checking status and starting the child.
func (b *Rimokon) show(body object) (answer, error) {
	name, id := word(body, "name"), word(body, "tv")
	// Use the buttons already sent to the phone. A status request here
	// can wait seconds for a slow TV. The CLI checks current settings again.
	b.mu.Lock()
	known := id == b.id && slices.ContainsFunc(b.shows, func(value any) bool {
		button, _ := value.(object)
		return word(button, "name") == name
	})
	b.mu.Unlock()
	if id == "" || !config.ShowName(name) || !known {
		return answer{}, badRequest("unknown show on this TV")
	}
	ok, msg := b.startVideo(id, youtubeTimeout, "", b.argv("="+id, "show", name)...)
	if !ok {
		return ran(false, msg)
	}
	return answer{ok: true, data: youtube.WithoutWaits(msg)}, nil
}

// scene runs a scene. One named like one of rimokon's commands can't: rimokon would run the command,
// which may be none of those the page may run.
func (b *Rimokon) scene(body object) (answer, error) {
	name := word(body, "name")
	if nameRe.MatchString(name) && !b.IsCommand(name) {
		if st, err := os.Stat(filepath.Join(b.Scenes, name)); err == nil && st.Mode().IsRegular() {
			return opened(b.startScene(name))
		}
	}
	return answer{}, badRequest("unknown scene")
}

func (b *Rimokon) use(body object) (answer, error) {
	if b.TV != "" {
		return answer{}, badRequest("this page is pinned to " + b.TV + " (rimokon -t)")
	}
	tv := word(body, "tv")
	if !b.isTV(tv) {
		return answer{}, badRequest("unknown TV")
	}
	defer b.beginChange()()
	b.forgetTV()
	return ran(b.rimokon(usual, "", "use", tv))
}

func (b *Rimokon) typeText(body object) (answer, error) {
	text, err := line(body["text"], 300)
	if err != nil {
		return answer{}, err
	}
	if youtube.IsLink(text) { // it would end up in the TV's search history: it plays instead
		return answer{}, badRequest("that's a link: play it with Play link")
	}
	enter := body["enter"] == true
	return b.inTurn(&b.keys, body, true, func(t turn) answer {
		// Through the pipe, text also reaches Plex's, Prime Video's and Shahid's letter grids
		how, why := b.sendPipe("text "+text, t)
		switch {
		case how == notSent:
			return answer{msg: why} // and no Enter after half of it
		case how == sent && !enter:
			return answer{ok: true}
		case how == sent:
			// The text is on the TV already: only the Enter is left, never the text again
			if how, _ = b.sendPipe("enter", t); how == noPipe {
				ok, _ := b.rimokon(usual, "", "tv", "key", "ENTER")
				if ok {
					how = sent
				}
			}
			if how != sent {
				return answer{msg: enterLost}
			}
			return answer{ok: true}
		}
		args := []string{"tv", "type", "--stdin"}
		if enter {
			args = []string{"tv", "type", "--enter", "--stdin"}
		}
		ok, msg := b.rimokon(usual, text, args...)
		return answer{ok: ok, msg: msg}
	})
}

// searchFor is a search's words; a link isn't words to search for: it plays, as Play link would,
// and played is how that went.
func (b *Rimokon) searchFor(body object) (q string, played *answer, err error) {
	q, err = line(body["q"], 120)
	if err == nil && youtube.IsLink(q) {
		a, err := b.link(object{"url": q})
		return "", &a, err
	}
	return q, nil, err
}

// search is a YouTube search, its videos shown on the page.
func (b *Rimokon) search(body object) (answer, error) {
	q, played, err := b.searchFor(body)
	if err != nil {
		return answer{}, err
	}
	if played != nil {
		if played.ok {
			played.data = []object{}
		}
		return *played, nil
	}
	ok, out := b.rimokon(40*time.Second, q, "tv", "ytsearch", "--stdin")
	if !ok {
		return answer{msg: out}, nil
	}
	results := []object{}
	for _, row := range textfmt.SplitLines(out) {
		v, _ := parse([]byte(row))
		video, _ := v.(object)
		if id, _ := video["id"].(string); youtube.IsID(id) && len(results) < 12 {
			results = append(results, object{"id": id, "title": video["title"], "channel": video["channel"], "duration": video["duration"]})
		}
	}
	return answer{ok: true, data: results}, nil
}

// tvSearch is a search in the TV's own YouTube app, its results on the TV (for an LG: rimokon says
// so for the others).
func (b *Rimokon) tvSearch(body object) (answer, error) {
	q, played, err := b.searchFor(body)
	if err != nil {
		return answer{}, err
	}
	if played != nil {
		return *played, nil
	}
	defer b.beginChange()()
	ok, msg := b.rimokon(youtubeTimeout, q, "youtube", "search", "--on-tv", "--stdin")
	if !ok {
		return answer{msg: msg}, nil
	}
	// Its last line says how it went (the lg driver's ytShown, ytLeft, ytUnsure)
	said, how := msg[strings.LastIndexByte(msg, '\n')+1:], "shown"
	switch {
	case strings.Contains(said, "wasn't sent again"):
		how = "left"
	case strings.Contains(said, "didn't say what's on screen"):
		how = "unsure"
	}
	return answer{ok: true, data: object{"outcome": how}}, nil
}

func (b *Rimokon) youtube(body object) (answer, error) {
	id := word(body, "id")
	if !youtube.IsID(id) {
		return answer{}, badRequest("not a YouTube video id")
	}
	return ran(b.playYouTube(id))
}

// playYouTube plays a video, by its link or its id, in the YouTube app of the page's TV.
func (b *Rimokon) playYouTube(link string) (ok bool, out string) {
	return b.startVideo(b.tvNow(), youtubeTimeout, link, b.argv(b.TV, "tv", "youtube", "--stdin")...)
}

// link plays a link. A YouTube video plays in the TV's YouTube app, as from the bar's remote; a TV
// that only takes casting (or has no network) gets it cast, as any other link. A YouTube link with
// no video (a playlist, a channel) says so on every TV, never quoting it.
func (b *Rimokon) link(body object) (answer, error) {
	url := textfmt.Strip(word(body, "url"))
	if len([]rune(url)) > linkMax || !youtube.IsLink(url) {
		return answer{}, badRequest("not a web link")
	}
	video := youtube.LinkRe.MatchString(url)
	if video && youtube.VideoID(url) == "" {
		return answer{msg: youtube.NoVideo(url)}, nil
	}
	all, err := b.everywhere(body)
	if err != nil {
		return answer{}, err
	}
	if all { // on every TV at once: each one's own YouTube app, or a cast
		if b.TV != "" {
			return answer{}, b.pinned()
		}
		return ran(b.rimokon(youtubeTimeout, url, "cast", "--all", "--stdin"))
	}
	if video {
		if b.About(b.kindNow()).YouTube {
			return ran(b.playYouTube(url)) // the whole link, so its start time (t=) comes along
		}
	}
	return ran(b.rimokon(castTimeout, url, "cast", "--stdin"))
}

func (b *Rimokon) cast(body object) (answer, error) {
	argv := []string{"cast", word(body, "cmd")}
	switch cmd := argv[1]; {
	case cmd == "back":
		argv = []string{"cast", "seek", "-10"}
	case cmd == "forward":
		argv = []string{"cast", "seek", "+10"}
	case cmd == "louder": // where it plays on speakers: a TV has its own keys for that
		argv = []string{"cast", "vol", "up"}
	case cmd == "quieter":
		argv = []string{"cast", "vol", "down"}
	case cmd == "jump":
		n, _ := body["n"].(json.Number)
		at, err := strconv.Atoi(string(n))
		src := word(body, "src")
		if err != nil || at < 1 || src == "" {
			return answer{}, badRequest("jump needs a place in the queue and what's there")
		}
		if !b.queued(at, src) {
			return answer{msg: "the queue has changed; pick again"}, nil
		}
		argv = append(argv, strconv.Itoa(at))
	case !slices.Contains(castCmds, cmd):
		return answer{}, badRequest("unknown cast command")
	}
	if body["speakers"] == true && slices.Contains(startsAgain, argv[1]) {
		return b.orAsk(argv, body, usual, "")
	}
	defer b.beginChange()()
	return ran(b.run(argv, usual, ""))
}

// queued says whether the queue still has src at that place: the page's list may be some seconds old.
func (b *Rimokon) queued(at int, src string) bool {
	ok, out := b.look([]string{"cast", "status", "--json"}, 10*time.Second)
	v, _ := parse([]byte(out))
	state, _ := v.(object)
	queue, _ := state["queue"].([]any)
	if !ok || at > len(queue) {
		return false
	}
	row, _ := queue[at-1].(object)
	return word(row, "src") == src
}

// move goes on with what's on one TV on another. The page names both: the current TV may have changed
// since it was shown.
func (b *Rimokon) move(body object) (answer, error) {
	from, to := word(body, "from"), word(body, "to")
	switch {
	case b.TV != "":
		return answer{}, b.pinned()
	case !b.isTV(from) || !b.isTV(to):
		return answer{}, badRequest("unknown TV")
	case from == to:
		return answer{}, badRequest("move needs two different TVs")
	}
	ok, msg := b.startVideo(to, moveTimeout, "", b.Path(), "-t", "="+from, "move", "="+to)
	if !ok {
		return answer{msg: msg}, nil
	}
	return answer{ok: true, data: object{"said": lastWords(msg)}}, nil
}

// present turns the page of what's presented from this computer, or ends it.
func (b *Rimokon) present(body object) (answer, error) {
	cmd := word(body, "cmd")
	if cmd != "next" && cmd != "prev" && cmd != "stop" {
		return answer{}, badRequest("unknown presentation command")
	}
	defer b.beginChange()()
	// It answers once the TVs show the page
	return ran(b.run([]string{b.Path(), "present", cmd}, castTimeout, ""))
}

// webLink is a link to send to the TV: http or https, with a host, in one piece.
func webLink(v any) (string, error) {
	url, _ := v.(string)
	if url == "" {
		return "", badRequest("url must be a web link")
	}
	if len([]rune(url)) > linkMax {
		return "", badRequest(fmt.Sprintf("the link is longer than %d characters", linkMax))
	}
	// Not even a Unicode line break: cast splits what comes on stdin into lines
	if strings.ContainsFunc(url, func(c rune) bool { return c == ' ' || !unicode.IsPrint(c) }) {
		return "", badRequest("the link can't contain spaces or control characters")
	}
	u, err := weburl.SplitURL(url)
	if err == nil {
		err = weburl.CheckNetloc(u.Netloc) // no look-alike slash in the host (x／y)
	}
	if scheme := strings.ToLower(u.Scheme); err != nil || scheme != "http" && scheme != "https" || u.Hostname() == "" {
		return "", badRequest("only http and https links can be sent to the TV")
	}
	return url, nil
}

// withStart is a YouTube link with t= set to start (seconds), where cast starts it.
func withStart(url string, start any) (string, error) {
	if start == nil {
		return url, nil
	}
	n, isNumber := start.(json.Number)
	secs, err := strconv.Atoi(string(n))
	if !isNumber || err != nil || secs < 0 || secs > startMax {
		return "", badRequest(fmt.Sprintf("start must be whole seconds, 0 to %d", startMax))
	}
	if !youtubeLink.MatchString(url) {
		return "", badRequest("start is only for YouTube links")
	}
	// Only t= and start= go; the rest of the link stays exactly as it came
	url, fragment, hasFragment := strings.Cut(url, "#")
	url, query, _ := strings.Cut(url, "?")
	var keep []string
	for _, part := range strings.Split(query, "&") {
		if name, _, _ := strings.Cut(part, "="); part != "" && name != "t" && name != "start" {
			keep = append(keep, part)
		}
	}
	if secs > 0 {
		keep = append(keep, fmt.Sprintf("t=%d", secs))
	}
	if len(keep) > 0 {
		url += "?" + strings.Join(keep, "&")
	}
	if hasFragment {
		url += "#" + fragment
	}
	return url, nil
}

// send is POST /cast: play a link now, or add it to the queue, on the TV asked for or the current
// one.
func (b *Rimokon) send(body object) (answer, error) {
	url, err := webLink(body["url"])
	if err == nil {
		url, err = withStart(url, body["start"])
	}
	if err != nil {
		return answer{}, err
	}
	mode, given := body["mode"]
	if !given {
		mode = "now"
	}
	if mode != "now" && mode != "queue" {
		return answer{}, badRequest("mode must be now or queue")
	}
	all, err := b.everywhere(body)
	if err != nil {
		return answer{}, err
	}
	if all {
		if mode != "now" {
			return answer{}, badRequest("a broadcast plays now; it has no queue")
		}
		if b.TV != "" {
			return answer{}, b.pinned()
		}
		defer b.beginChange()()
		ok, msg := b.rimokon(castTimeout, url, "cast", "play", "--all", "--stdin")
		return answer{ok, msg, object{"tv": nil, "all": true, "mode": mode}}, nil
	}
	tv, isText := body["tv"].(string)
	switch {
	case !isText && body["tv"] != nil:
		return answer{}, badRequest("tv must be the name of a TV")
	case tv != "" && b.TV != "" && tv != b.TV:
		return answer{}, b.pinned()
	case tv != "" && !b.isTV(tv):
		return answer{}, badRequest("unknown TV")
	case tv == "":
		tv = b.TV
	}
	defer b.beginChange()()
	how := "play"
	if mode == "queue" {
		how = "add"
	}
	data := object{"tv": nil, "mode": mode}
	if tv != "" {
		data["tv"] = tv
	}
	ok, msg := b.run(b.argv(tv, "cast", how, "--stdin"), castTimeout, url)
	return answer{ok, msg, data}, nil
}
