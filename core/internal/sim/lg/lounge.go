//go:build linux || darwin

package lg

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// ----- YouTube's lounge: how a remote tells the YouTube app what to play -----
//
// The lounge is a service of YouTube's on the internet, not the TV's. Here it's on the control
// port, and goes on while the TV is off. A program finds it with
// RIMOKON_TEST_LOUNGE_URL=LoungeURL(host), and no program without that.
//
// A remote asks for the token of the screen that DIAL named, links itself to it (RID=1), sends the
// app commands (RID=2, 3, ...) and listens for what the app says (RID=rpc). The paths, the fields
// and the events are those that Rimokon's own client, shared/youtube, uses with the real service.
//
// "youtube_picker" is YouTube asking who's watching. On a real LG (#149, #152) it then takes the
// video and plays it behind its list of accounts, where it's heard but not seen, and the lounge
// doesn't say that it plays until an account is chosen (takesVideo).
//
// A real one says more on a new link than this does, some seconds late: the volume, and what plays or that nothing
// does.
//
// Not known of the real one, as it wasn't recorded: how it refuses a screen or a link that it
// doesn't know (here: no screen, 401, 400), and what it says when the app closes (here the links
// end at once, as one that's gone does) or the TV goes off (here nothing: a remote has to find out
// by itself).

// LoungeState is the YouTube app as the lounge's remotes deal with it.
type LoungeState struct {
	Picker []string     `json:"picker"` // it asks who's watching until these keys are pressed, one after the other
	Links  int          `json:"links"`  // the remotes that linked themselves to it, so far
	Sent   []LoungeSent `json:"sent"`   // what they told it
	Video  string       `json:"video"`  // the video it plays ("": none), seen or not
	Start  int          `json:"start"`  // from here, in seconds
}

// LoungeSent is a command that a remote sent the app.
type LoungeSent struct {
	Remote  string `json:"remote"` // the name that the remote gave
	Command string `json:"command"`
	Video   string `json:"video"`
	Start   int    `json:"start"`
}

// lounge is the service's side.
type lounge struct {
	links   map[string]*loungeLink // by their session's id
	offline bool                   // the TV's app can't reach YouTube
	pressed []string               // the last keys pressed while it asked who's watching
	opened  time.Time              // when the app came on the screen
	list    string                 // the video in the app's list, whether it plays or not
	held    *LoungeSent            // the video that waits for an account
	says    any                    // what the app answers when it's asked what plays: fields, or false for nothing at all (nil: what's true)
}

// loungeLink is one remote's link, and everything that was said on it.
type loungeLink struct {
	remote string
	said   []string      // event n, as JSON: [n, [name, data, ...]]
	more   chan struct{} // closed when there's more, or nothing will follow
	over   bool
}

const loungePath = "/lounge"

// LoungeURL is the lounge of the simulated TV at host.
func LoungeURL(host string) string {
	return "http://" + net.JoinHostPort(host, strconv.Itoa(controlPort)) + loungePath
}

func (s *Sim) loungeRoutes() simkit.Routes {
	return simkit.Routes{
		{Methods: "POST", Path: loungePath + "/pairing/get_lounge_token_batch", Handle: s.loungeTokens},
		{Path: loungePath + "/bc/bind", Handle: s.loungeBind},
	}
}

// inLounge is the lounge's state, from its first use on (s.mu held).
func (s *Sim) inLounge() *LoungeState {
	if s.st.Lounge == nil {
		s.st.Lounge = &LoungeState{Picker: []string{}, Sent: []LoungeSent{}}
	}
	return s.st.Lounge
}

// clone is a copy of it, for State.
func (l *LoungeState) clone() *LoungeState {
	if l == nil {
		return nil
	}
	c := *l
	c.Picker, c.Sent = append([]string{}, l.Picker...), append([]LoungeSent{}, l.Sent...)
	return &c
}

func loungeToken(screen string) string { return "lounge-token-" + screen }

// loungeScreen is the screen that the lounge knows, "" for none (s.mu held).
func (s *Sim) loungeScreen() string {
	if s.lounge.offline {
		return ""
	}
	return s.st.DIAL.Screen
}

// loungeTokens answers with the token of the screen asked for, if it's this TV's.
func (s *Sim) loungeTokens(w http.ResponseWriter, r *http.Request, _ string) {
	r.ParseForm()
	id := r.PostForm.Get("screen_ids")
	s.mu.Lock()
	known := id != "" && id == s.loungeScreen()
	s.mu.Unlock()
	screens := []any{}
	if known {
		screens = append(screens, simkit.Dict("screenId", id, "loungeToken", loungeToken(id)))
	}
	simkit.ReplyJSON(w, 200, simkit.Dict("screens", screens))
}

// loungeBind links a remote, listens for it, or takes its command.
func (s *Sim) loungeBind(w http.ResponseWriter, r *http.Request, _ string) {
	q := r.URL.Query()
	r.ParseForm()
	s.mu.Lock()
	if q.Get("RID") == "1" {
		defer s.mu.Unlock()
		if screen := s.loungeScreen(); screen == "" || q.Get("loungeIdToken") != loungeToken(screen) {
			simkit.Error(w, http.StatusUnauthorized)
			return
		}
		simkit.Reply(w, 200, "text/plain", loungePiece(s.linkRemote(q.Get("name")).said))
		return
	}
	link := s.lounge.links[q.Get("SID")]
	s.mu.Unlock()
	switch {
	case link == nil:
		simkit.Reply(w, http.StatusBadRequest, "text/plain", "Unknown SID")
	case q.Get("RID") == "rpc":
		last, _ := strconv.Atoi(q.Get("AID"))
		s.loungeListen(w, r, link, last+1)
	default:
		s.loungeCommand(link, r)
		simkit.Reply(w, 200, "text/plain", "")
	}
}

// loungePiece is a piece of what the service sends: its length, then a list of events.
func loungePiece(events []string) string {
	list := "["
	for i, e := range events {
		if i > 0 {
			list += ","
		}
		list += e
	}
	list += "]"
	return fmt.Sprintf("%d\n%s\n", len(list), list)
}

// linkRemote is a new link, which opens with its ids and, when something plays, with that
// (s.mu held).
func (s *Sim) linkRemote(remote string) *loungeLink {
	link := &loungeLink{remote: remote, more: make(chan struct{})}
	sid := randomHex(8)
	link.say("c", sid, "", 8)
	link.say("S", randomHex(8))
	link.say("loungeStatus", map[string]string{"devices": "[]"})
	if s.lounge.list != "" && s.unanswered() {
		link.say("playlistModified", map[string]string{"firstVideoId": s.lounge.list, "videoId": s.lounge.list})
		link.say("onAutoplayModeChanged", map[string]string{"autoplayMode": "ENABLED"})
		link.say("onPlaylistModeChanged", map[string]string{"loopEnabled": "false", "shuffleEnabled": "false"})
	}
	s.saysWhatPlays(link)
	if s.lounge.links == nil {
		s.lounge.links = map[string]*loungeLink{}
	}
	s.lounge.links[sid] = link
	s.inLounge().Links++
	return link
}

// say puts an event on the link.
func (l *loungeLink) say(event ...any) {
	b, err := json.Marshal([]any{len(l.said), event})
	if err != nil {
		panic(err) // the simulator's own words
	}
	l.said = append(l.said, string(b))
	l.tell()
}

func (l *loungeLink) tell() {
	close(l.more)
	l.more = make(chan struct{})
}

// loungeListen sends what's said on the link from event number next on, as it comes, until the link or
// the listener goes.
func (s *Sim) loungeListen(w http.ResponseWriter, r *http.Request, link *loungeLink, next int) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	out := http.NewResponseController(w)
	out.Flush()
	for {
		s.mu.Lock()
		said, more, over := link.said[min(next, len(link.said)):], link.more, link.over
		s.mu.Unlock()
		if len(said) > 0 {
			next += len(said)
			io.WriteString(w, loungePiece(said))
			out.Flush()
		}
		if over {
			return
		}
		select {
		case <-more:
		case <-r.Context().Done():
			return
		case <-s.done:
			return
		}
	}
}

// loungeCommand notes what a remote sends the app, and has the app do it if it's setPlaylist or getNowPlaying:
// the others aren't needed yet.
func (s *Sim) loungeCommand(link *loungeLink, r *http.Request) {
	form := r.PostForm
	sent := LoungeSent{Remote: link.remote, Command: form.Get("req0__sc"), Video: form.Get("req0_videoId")}
	sent.Start, _ = strconv.Atoi(form.Get("req0_currentTime"))
	s.mu.Lock()
	defer s.mu.Unlock()
	app := s.inLounge()
	app.Sent = append(app.Sent, sent)
	if s.st.Power == off || s.st.Power == activeStandby || !s.running[youTube] {
		return
	}
	switch sent.Command {
	case "getNowPlaying":
		s.answersWhatPlays(link)
		return
	case "setPlaylist":
	default:
		return
	}
	links := slices.Collect(maps.Values(s.lounge.links))
	if s.unanswered() {
		s.takesVideo(sent.Video, links)
	}
	s.lounge.list = sent.Video
	if a := s.st.Accounts; a != nil && !a.Behind && s.unanswered() {
		s.lounge.held = &sent
		return
	}
	app.Video, app.Start = sent.Video, sent.Start
	s.saysWhatPlays(links...)
}

// takesVideo tells these links that the app has a video in its list, while it asks who's watching: a real LG
// said just this on 2 January 2027, and nothing after it (#152). What it says with one that's heard behind the
// question wasn't recorded, only that it doesn't say that it plays (s.mu held).
func (s *Sim) takesVideo(video string, links []*loungeLink) {
	for _, link := range links {
		link.say("playlistModified", map[string]string{"firstVideoId": video, "videoId": video})
	}
}

// answersWhatPlays is the app's answer to a remote that asks: as a real LG's, which was asked on 2 January 2027
// while a video played, on its home page, and while it asked who's watching. That it names a video which is
// heard behind the question, and answers that remote alone, are guesses (s.mu held).
func (s *Sim) answersWhatPlays(link *loungeLink) {
	app := s.inLounge()
	said := map[string]string{"listId": "RQ"}
	switch says := s.lounge.says.(type) {
	case nil:
		if app.Video != "" {
			said = map[string]string{"videoId": app.Video, "currentTime": strconv.Itoa(app.Start), "duration": "600", "state": "1"}
		}
	case map[string]string:
		said = says
	default: // it doesn't answer
		return
	}
	link.say("nowPlaying", said)
}

// youtubePlaysFrom is what "youtube_plays" asks for.
func youtubePlaysFrom(v any) (any, error) {
	if v == nil || v == false {
		return v, nil
	}
	said := map[string]string{}
	if err := json.Unmarshal([]byte(simkit.JSON(v)), &said); err != nil || len(said) == 0 {
		return nil, errors.New(`youtube_plays is {"videoId": "...", "state": "1"}, false or null`)
	}
	return said, nil
}

// saysWhatPlays tells these links what the app plays: nothing while it asks who's watching
// (s.mu held).
func (s *Sim) saysWhatPlays(links ...*loungeLink) {
	app := s.st.Lounge
	if app == nil || app.Video == "" || s.unanswered() {
		return
	}
	for _, link := range links {
		at := strconv.Itoa(app.Start)
		link.say("nowPlaying", map[string]string{"videoId": app.Video, "currentTime": at, "duration": "600", "state": "3"})
		link.say("onStateChange", map[string]string{"currentTime": at, "duration": "600", "state": "1"})
	}
}

// pressedInYouTube is a key for it, whoever pressed it: the last of the picker's row chooses an
// account (s.mu held).
func (s *Sim) pressedInYouTube(key string) {
	app := s.st.Lounge
	if app == nil || len(app.Picker) == 0 || s.st.App != youTube {
		return
	}
	s.lounge.pressed = append(s.lounge.pressed, key)
	if over := len(s.lounge.pressed) - len(app.Picker); over > 0 {
		s.lounge.pressed = s.lounge.pressed[over:]
	}
	if slices.Equal(s.lounge.pressed, app.Picker) {
		s.askWho(nil)
	}
}

// askWho has the app ask who's watching until these keys are pressed, or no longer, with none
// (s.mu held).
func (s *Sim) askWho(keys []string) {
	app := s.inLounge()
	app.Picker, s.lounge.pressed = append([]string{}, keys...), nil
	if len(keys) == 0 {
		s.saysWhatPlays(slices.Collect(maps.Values(s.lounge.links))...)
	}
}

// leaveLounge is the end of the app, or of its connection to YouTube: of what it plays, and of
// every link to it (s.mu held).
func (s *Sim) leaveLounge() {
	for _, link := range s.lounge.links {
		link.over = true
		link.tell()
	}
	clear(s.lounge.links)
	s.lounge.held, s.lounge.list = nil, ""
	if app := s.st.Lounge; app != nil {
		app.Video, app.Start = "", 0
	}
}

// keyNames is a list of keys, as the pointer socket has them.
func keyNames(name string, v any) ([]string, error) {
	list, ok := v.([]any)
	keys := []string{}
	for _, x := range list {
		key, isText := x.(string)
		keys, ok = append(keys, key), ok && isText && key != ""
	}
	if !ok {
		return nil, errors.New(name + ` is ["RIGHT", "ENTER", ...]`)
	}
	return keys, nil
}
