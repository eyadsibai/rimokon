//go:build linux || darwin

package sonos

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/netdial"
)

// What the rooms of a House play. A group plays what its coordinator was given, so each group has one source. What
// follows is from these documents. What they leave open is refused, so that no client builds on a guess.
//
// https://sonos.svrooij.io/services/av-transport.html: SetAVTransportURI gives a player what to play. A player that
// follows another one says that it's PLAYING whatever happens, and refuses Seek with 701. 800 is "Command not
// supported or not a coordinator".
//
// https://docs.sonos.com/docs/streaming-basics and https://docs.sonos.com/docs/supported-audio-formats: a player
// asks for a file with HEAD, for its length and whether it can jump in it, and then with GET. After a pause or a
// jump it asks for the rest, with Range. It plays the types below.
//
// https://soco.readthedocs.io/en/v0.13/releases/0.13.html and
// https://en.community.sonos.com/advanced-setups-229000/chunked-encoding-transfer-and-mp3-a-technical-question-6763502:
// an MP3 whose length isn't said doesn't play from http://. With x-rincon-mp3radio:// before its address it's a radio
// station, which has no length and no place to jump to.
//
// Which rooms of a group ask for the file isn't written down. Here it's the coordinator, which was given it.

// plays are the types a Sonos plays over HTTP.
var plays = []string{"audio/mpeg", "audio/mp3", "audio/mpeg3", "audio/mp4", "audio/aac", "audio/flac", "application/ogg",
	"audio/wma", "audio/x-ms-wma"}

const station = "x-rincon-mp3radio://"

// source is what a group plays, under its Household's mu.
type source struct {
	uri, meta string // the coordinator's own queue, which has the built-in track, or an address
	state     string
	length    time.Duration // 0: not known
	size      int64         // the file's, when it can jump in it
	at        time.Duration // where it was when its clock last started or stopped
	since     time.Time
	stop      context.CancelFunc // ends the request that runs
	turn      int                // each request's own: one that ends late changes nothing
}

// Fetch is one request of a room for what it plays.
type Fetch struct {
	Method, URL, Range string
	Status             int // 0: no answer
	Type               string
	Bytes              int64
	Done               bool
}

const ownQueue = "x-rincon-queue:"

func queue(uid, state string) *source {
	return &source{uri: ownQueue + uid + "#0", state: state, since: time.Now()}
}

func (src *source) address() bool { return !strings.HasPrefix(src.uri, ownQueue) }

// now is where it is.
func (src *source) now() time.Duration {
	at := src.at
	if src.state == "PLAYING" {
		at += time.Since(src.since)
	}
	if src.length > 0 {
		at = min(at, src.length)
	}
	return at
}

func (src *source) ends() {
	if src.stop != nil {
		src.stop()
	}
	src.state, src.at, src.stop = "STOPPED", 0, nil
	src.turn++
}

// plays is what uid's group plays, and who leads it. One that came to its end has stopped.
func (h *Household) plays(uid string) (src *source, lead string) {
	lead = h.coordinator(uid)
	src = h.sources[lead]
	if src.length > 0 && src.state == "PLAYING" && src.now() >= src.length {
		src.ends()
	}
	return src, lead
}

// moved is for a room that was taken out of its group, which next leads from now on ("": it led nobody). Those that
// are left play on. What it has itself is its own queue, which doesn't start (h.mu held).
func (h *Household) moved(uid, next string) {
	src := h.sources[uid]
	h.sources[uid] = queue(uid, "STOPPED")
	switch {
	case src == nil: // it followed another one
	case next == "":
		src.ends()
	default:
		h.sources[next] = src
		if !src.address() {
			src.uri = ownQueue + next + "#0"
		} else if src.state == "PLAYING" || src.state == "TRANSITIONING" {
			src.at, src.since = src.now(), time.Now()
			h.fetch(next, src)
		}
	}
}

func (h *Household) state(uid string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	src, _ := h.plays(uid)
	return src.state
}

// playback sets it, as a test does.
func (h *Household) playback(uid, state string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	src, _ := h.plays(uid)
	src.at, src.since, src.state = src.now(), time.Now(), state
}

// Ends has what this room's group plays come to its end.
func (s *Sim) Ends() {
	s.mu.Lock()
	h := s.house
	s.mu.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	src, _ := h.plays(s.uid)
	src.ends()
}

// Queue has the group of the room with this name play the queue of the one that leads it, in place of what it had: as
// somebody does in the Sonos app.
func (h *Household) Queue(name string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	src, lead := h.plays(h.called(name))
	src.ends()
	src.uri, src.meta, src.length, src.size, src.state, src.since = ownQueue+lead+"#0", "", 0, 0, "PLAYING", time.Now()
}

// transport carries out an AVTransport action, for a room that's in a House. Done is false for what a room that's on
// its own answers alike: the built-in track.
func (h *Household) transport(uid, action string, args Args) (out Args, err error, done bool) {
	switch leader, joins := strings.CutPrefix(args.Get("CurrentURI"), "x-rincon:"); {
	case action == "SetAVTransportURI" && joins:
		if !h.join(uid, leader) {
			return nil, fault(402), true
		}
		return nil, nil, true
	case action == "BecomeCoordinatorOfStandaloneGroup":
		return Args{{"DelegatedGroupCoordinatorID", h.leave(uid)}, {"NewGroupID", uid + ":2"}}, nil, true
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	src, lead := h.plays(uid)
	if strings.HasPrefix(action, "Get") {
		out, done = src.says(action, uid, lead)
		return out, nil, done
	}
	code := 0
	if lead != uid {
		code = map[bool]int{true: 701, false: 800}[action == "Seek"]
	} else {
		code = h.change(uid, src, action, args)
	}
	if code != 0 {
		return nil, fault(code), true
	}
	return nil, nil, true
}

// change does what a coordinator is asked to, or returns the code of its refusal (h.mu held).
func (h *Household) change(uid string, src *source, action string, args Args) (refused int) {
	radio := strings.HasPrefix(src.uri, station)
	switch action {
	case "SetAVTransportURI":
		uri, meta := html.UnescapeString(args.Get("CurrentURI")), html.UnescapeString(args.Get("CurrentURIMetaData"))
		if !strings.HasPrefix(uri, "http://") && !strings.HasPrefix(uri, station) {
			return 402
		}
		src.ends()
		src.uri, src.meta, src.length, src.size = uri, meta, 0, 0
		if m := lasts.FindStringSubmatch(meta); m != nil && !strings.HasPrefix(uri, station) {
			src.length = max(0, span(m[1]))
		}
	case "Play":
		switch {
		case src.state == "PLAYING" || src.state == "TRANSITIONING":
		case src.address():
			src.state = "TRANSITIONING"
			h.fetch(uid, src)
		default:
			src.state, src.since = "PLAYING", time.Now()
		}
	case "Pause":
		if src.state != "PLAYING" {
			return 701
		}
		src.at, src.state = src.now(), "PAUSED_PLAYBACK"
		if radio && src.stop != nil { // it asks anew when it goes on
			src.stop()
		}
	case "Stop":
		src.ends()
	case "Seek":
		to := span(args.Get("Target"))
		if args.Get("Unit") != "REL_TIME" || to < 0 || src.size == 0 || src.state != "PLAYING" && src.state != "PAUSED_PLAYBACK" {
			return 701
		}
		src.at, src.since = to, time.Now()
		if src.state == "PLAYING" {
			h.fetch(uid, src)
		}
	}
	return 0
}

// says is what the room uid answers of what its group plays.
func (src *source) says(action, uid, lead string) (Args, bool) {
	uri, meta, duration, at, state := src.uri, src.meta, "0:00:00", clock(src.now()), src.state
	if src.length > 0 {
		duration = clock(src.length)
	}
	if lead != uid {
		uri, meta, duration, at, state = "x-rincon:"+lead, "", "0:00:00", "NOT_IMPLEMENTED", "PLAYING"
	}
	switch {
	case action == "GetTransportInfo":
		return Args{{"CurrentTransportState", state}, {"CurrentTransportStatus", "OK"}, {"CurrentSpeed", "1"}}, true
	case lead == uid && !src.address():
		return nil, false
	case action == "GetPositionInfo":
		return Args{{"Track", "1"}, {"TrackDuration", duration}, {"TrackMetaData", meta}, {"TrackURI", uri},
			{"RelTime", at}, {"AbsTime", "NOT_IMPLEMENTED"}, {"RelCount", "2147483647"}, {"AbsCount", "2147483647"}}, true
	}
	return Args{{"NrTracks", "1"}, {"MediaDuration", "NOT_IMPLEMENTED"}, {"CurrentURI", uri},
		{"CurrentURIMetaData", meta}, {"NextURI", ""}, {"NextURIMetaData", ""}, {"PlayMedium", "NETWORK"},
		{"RecordMedium", "NOT_IMPLEMENTED"}, {"WriteStatus", "NOT_IMPLEMENTED"}}, true
}

// fetch has the room uid ask for what src plays, from where src is (h.mu held).
func (h *Household) fetch(uid string, src *source) {
	if src.stop != nil {
		src.stop()
	}
	room := h.rooms[uid]
	ctx, stop := context.WithCancel(room.ctx)
	src.stop = stop
	src.turn++
	turn, was := src.turn, *src
	go func() {
		defer stop()
		size := was.size
		// mine has do done, while nothing else was asked of the room
		mine := func(do func()) {
			h.mu.Lock()
			defer h.mu.Unlock()
			if src.turn == turn {
				do()
			}
		}
		err := room.reads(ctx, was, &size, func() {
			mine(func() {
				src.size = size
				if src.state == "TRANSITIONING" {
					src.state, src.since = "PLAYING", time.Now()
				}
			})
		})
		if err != nil {
			mine(func() {
				if src.state == "TRANSITIONING" {
					src.ends()
				}
			})
		}
	}()
}

// reads asks for what src was, and calls begins once some of it has come. It fails when that's nothing it can play.
func (s *Sim) reads(ctx context.Context, src source, size *int64, begins func()) error {
	link, radio := strings.CutPrefix(src.uri, station)
	if radio {
		link = "http://" + link
	} else if *size == 0 {
		if resp, _, err := s.ask(ctx, "HEAD", link, 0); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				*size = max(0, resp.ContentLength)
			}
		}
	}
	from, good := int64(0), http.StatusOK
	if *size > 0 && src.length > 0 {
		from = int64(float64(*size) * src.at.Seconds() / src.length.Seconds())
	}
	if from > 0 {
		good = http.StatusPartialContent
	}
	resp, f, err := s.ask(ctx, "GET", link, from)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	kind, _, _ := strings.Cut(resp.Header.Get("Content-Type"), ";")
	if resp.StatusCode != good || !slices.Contains(plays, kind) || kind == "audio/mpeg" && !radio && resp.ContentLength < 0 ||
		radio && kind != "audio/mpeg" {
		return fmt.Errorf("it can't play %s %s", resp.Status, kind)
	}
	part := make([]byte, 32*1024)
	for begun := false; ; {
		n, err := resp.Body.Read(part)
		s.mu.Lock()
		f.Bytes += int64(n)
		f.Done = err != nil
		s.mu.Unlock()
		if n > 0 && !begun {
			begun = true
			begins()
		}
		switch {
		case err == io.EOF && begun:
			return nil
		case err != nil:
			return err
		}
	}
}

// ask is one request, from the room's own address. Its State has it.
func (s *Sim) ask(ctx context.Context, method, link string, from int64) (*http.Response, *Fetch, error) {
	s.mu.Lock()
	blocked := s.blocked
	s.mu.Unlock()
	if blocked {
		return nil, nil, errors.New("nobody can be reached")
	}
	req, err := http.NewRequestWithContext(ctx, method, link, nil)
	if err != nil {
		return nil, nil, err
	}
	f := &Fetch{Method: method, URL: link}
	if from > 0 {
		f.Range = "bytes=" + strconv.FormatInt(from, 10) + "-"
		req.Header.Set("Range", f.Range)
	}
	req.Header.Set("User-Agent", server)
	s.mu.Lock()
	s.fetches = append(s.fetches, f)
	s.mu.Unlock()
	dialer := netdial.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(s.host)}}
	transport := &http.Transport{DialContext: dialer.DialContext, DisableKeepAlives: true, DisableCompression: true}
	resp, err := transport.RoundTrip(req)
	s.mu.Lock()
	defer s.mu.Unlock()
	f.Done = err != nil || method == "HEAD"
	if err != nil {
		return nil, nil, err
	}
	f.Status, f.Type = resp.StatusCode, resp.Header.Get("Content-Type")
	return resp, f, nil
}

var (
	lasts = lazy.Pattern(`<res [^>]*duration="([^"]+)"`)
	times = lazy.Pattern(`^(\d+):(\d\d):(\d\d)(?:\.\d+)?$`)
)

// span is the time in "1:02:03", and less than nothing for anything else.
func span(s string) time.Duration {
	m := times.FindStringSubmatch(s)
	if m == nil {
		return -1
	}
	var d time.Duration
	for _, part := range m[1:] {
		n, _ := strconv.Atoi(part)
		d = d*60 + time.Duration(n)*time.Second
	}
	return d
}

func clock(d time.Duration) string {
	s := int(d / time.Second)
	return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
}
