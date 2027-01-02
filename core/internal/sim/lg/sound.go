//go:build linux || darwin

package lg

import (
	"bytes"
	"context"
	"io"
	"mime"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/netdial"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// Sound has the renderer list what it plays, and do with sound what a real LG did on 2027-01-02. It
// says TRANSITIONING at 0:00 while it reads the sound, and answers the Play that starts it only then:
//   - A file of a type it lists plays. Its answers took 1.6-3.1 s.
//   - A stream without a length doesn't, whether it's MP3, AAC (ADTS), FLAC or L16: it read all of it,
//     answered UPnP's 501 after 1.3-2.9 s, and said STOPPED from then on.
//   - A WAV stream without a length does, until it ends or for as long as its header says, whichever is
//     sooner. That's the length that the TV gives, too.
//   - Opus, listed or not, has it say TRANSITIONING without end, and Play gets no answer.
type Sound struct {
	// Takes is how long its answer to Play takes, when it gives one.
	Takes time.Duration
	// Fails is a type that it lists, but whose file it can't play after all: it's as a stream without a
	// length. None was seen on the real TV: it's what the caster has to cope with.
	Fails string
}

// RealSound takes as long as the real TV did.
func RealSound() *Sound { return &Sound{Takes: 2 * time.Second} }

// Plays are the types that the real LG listed.
var Plays = []string{
	"audio/L16;rate=44100;channels=1", "audio/L16;rate=44100;channels=2", "audio/flac", "audio/mp3", "audio/mp4", "audio/mpeg",
	"audio/mpeg3", "audio/vnd.dlna.adts", "audio/wav", "audio/wma", "audio/x-flac", "audio/x-ms-wma", "audio/x-ogg", "audio/x-wav",
	"image/bmp", "image/jpeg", "image/jps", "image/mpo", "image/png", "image/x-jps",
	"video/avi", "video/mp2t", "video/mp2ts", "video/mp4", "video/mpeg", "video/mts", "video/realmedia", "video/realvideo",
	"video/vnd.dlna.mpeg-tts", "video/x-matroska", "video/x-ms-asf", "video/x-ms-avi", "video/x-ms-wmv", "video/x-msvideo",
}

// listening is a sound that the renderer was told to play and is still reading.
type listening struct {
	uri   string
	plays chan bool // whether it does, once that's known
	over  chan struct{}
}

// listens has the renderer do with one action what Options.Sound says, its player having done it; from is
// the state before (s.mu held). It returns the sound that the action has it read, whose end its answer
// waits for.
func (s *Sim) listens(action, body, from string, status int, reply *string) *listening {
	if s.opts.Sound == nil || status != 200 {
		return nil
	}
	switch action {
	case "SetAVTransportURI", "Stop":
		if s.listening != nil {
			close(s.listening.over)
			s.listening = nil
		}
		if action == "SetAVTransportURI" {
			s.isSound = strings.Contains(simkit.Arg(body, "CurrentURIMetaData"), "object.item.audioItem")
		}
	case "Play":
		if s.isSound && from != "PAUSED_PLAYBACK" && from != "PLAYING" {
			s.listening = &listening{uri: s.player.State().URI, plays: make(chan bool, 1), over: make(chan struct{})}
			return s.listening
		}
	case "GetTransportInfo":
		if s.listening != nil {
			*reply = strings.Replace(*reply, "<CurrentTransportState>PLAYING<", "<CurrentTransportState>TRANSITIONING<", 1)
		}
	case "GetPositionInfo":
		if s.listening != nil {
			*reply = simkit.Response(simkit.AVTransport, action, "<Track>1</Track><TrackDuration>0:00:00</TrackDuration><TrackURI>"+
				simkit.EscapeXML(s.listening.uri)+"</TrackURI><RelTime>0:00:00</RelTime>")
		}
	}
	return nil
}

// answers waits until it's known whether the sound plays, and is the answer to its Play.
func (s *Sim) answers(l *listening, status int, reply string) (int, string) {
	select {
	case plays := <-l.plays:
		if !plays {
			return 500, simkit.Fault(501, "Action Failed")
		}
	case <-l.over:
	case <-s.done:
	}
	return status, reply
}

// fetchSound reads a sound as the real TV does: it asks for its size, then for all of it. It returns the
// HTTP status.
func (s *Sim) fetchSound(ctx context.Context, l *listening) int {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ask := func(method string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, method, l.uri, nil)
		if err != nil {
			return nil, err
		}
		if method == http.MethodGet {
			req.Header.Set("Range", "bytes=0-")
		}
		dial := netdial.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(s.opts.Host)}}
		c := http.Client{Transport: &http.Transport{DisableKeepAlives: true, DialContext: dial.DialContext}}
		return c.Do(req)
	}
	began := time.Now()
	if resp, err := ask(http.MethodHead); err == nil {
		resp.Body.Close()
	}
	resp, err := ask(http.MethodGet)
	if err != nil {
		s.heard(l, began, false, 0)
		return 0
	}
	defer resp.Body.Close()
	kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	head := make([]byte, 128)
	n, _ := io.ReadFull(resp.Body, head)
	head = head[:n]
	rate, lasts, wav := simkit.WAVLength(head)
	switch {
	case bytes.Contains(head, []byte("OpusHead")):
		return resp.StatusCode // and nothing is ever known
	case resp.StatusCode >= 300 || n == 0 || !slices.Contains(Plays, kind) || kind == s.opts.Sound.Fails || resp.ContentLength < 0 && !wav:
		if resp.ContentLength < 0 { // all of it, or what a live one has by then
			enough := time.AfterFunc(max(time.Second, s.opts.Sound.Takes), cancel)
			io.Copy(io.Discard, resp.Body)
			enough.Stop()
		}
		s.heard(l, began, false, 0)
		return resp.StatusCode
	}
	s.heard(l, began, true, lasts)
	more, err := io.Copy(io.Discard, resp.Body)
	if made := time.Duration(float64(more+int64(n)) / float64(max(rate, 1)) * float64(time.Second)); wav && err == nil && made < lasts {
		s.player.Lasts(l.uri, made)
	}
	return resp.StatusCode
}

// heard is the end of its reading: the sound plays from now on, for as long as lasts (0: not known), or
// never does.
func (s *Sim) heard(l *listening, began time.Time, plays bool, lasts time.Duration) {
	select {
	case <-time.After(time.Until(began.Add(s.opts.Sound.Takes))):
	case <-l.over:
		return
	case <-s.done:
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listening != l {
		return
	}
	s.listening = nil
	if plays {
		if !s.opts.LoadTransition.on() {
			s.player.StartsLate(0)
		}
		s.player.Lasts(l.uri, lasts)
	} else {
		s.player.Ends(0)
	}
	l.plays <- plays
}
