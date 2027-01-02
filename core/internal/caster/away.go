package caster

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/demomode"
	"github.com/eyadsibai/rimokon/core/internal/shared/netdial"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// A TV on a remote route can't fetch anything from this computer (#191). But it has its own network, and mostly the
// web: so it gets a link as it is, and fetches that by itself. All else needs Rimokon at home.

const byItself = "this TV uses a remote route, so it has to fetch a link by itself. "

var (
	errAwayPage = errors.New(byItself + "This one doesn't lead straight to a video or music file. Run Rimokon at home to cast it, or use the TV's own app")
	errAwayList = errors.New(byItself + "This one is a playlist, or a stream in pieces (HLS or DASH), which has to be converted. " +
		"Run Rimokon at home to cast it, or use the TV's own app")
	errAwayYouTube = errors.New("this TV uses a remote route, so YouTube can't be streamed to it from here. The TV's own YouTube app can play the video: rimokon youtube <link>")
	errAwayApp     = errors.New("The TV's YouTube app didn't take the video. The TV uses a remote route, so Rimokon can't stream the video to it from here. Try again, or run Rimokon at home")
	errAwayOff     = errors.New("the TV doesn't answer, and it couldn't be turned on from here. To see why, run: rimokon on")
)

// awayUnfound is err, in better words, for a TV of this kind that's on, and whose player isn't found over a remote
// route. Nothing says whether one that can't be turned on from here is on, so err says what it may be.
func awayUnfound(kind string, err error) error {
	about := device.About(kind)
	if !about.WakeOnLAN {
		return err
	}
	why := "the TV's player didn't answer, and on a remote route its answer may not get through"
	if about.OpensLinks {
		why += ". To open the link on the TV instead, run: rimokon open <link>"
	}
	return errors.New(why)
}

// wakeAway is how long a TV away from home has to be turned on, by way of a computer there (route.Wake).
const wakeAway = 40 * time.Second

// Away is why a TV on a remote route can't take what a cast command gives it. It's nil when the TV may; and for what
// only the caster knows, what comes on stdin and a mistake in the words: it asks again, before it starts a service.
func Away(args []string) error {
	if len(args) > 0 && (args[0] == "play" || args[0] == "add") {
		args = args[1:]
	}
	srcs, flags, _, _, err := playOptions(args)
	if err != nil {
		return nil
	}
	if flags["--library"] {
		return route.ErrMedia
	}
	return takenAway(srcs, tvLine(""), flags["--transcode"], flags["--audio"])
}

// takenAway is Away for these files and links, and the TV with these settings (nil for none).
func takenAway(srcs []string, tv *config.Dict, transcode, audio bool) error {
	kind := ""
	if tv != nil {
		kind = tv.Value("kind")
	}
	for _, src := range srcs {
		it := item{Src: src, Transcode: transcode, Audio: audio}
		if IsURL(src) {
			it.Kind = "url"
		}
		if err := it.away(kind, usesCast(tv)); err != nil {
			return err
		}
	}
	return nil
}

// away is why a TV of this kind on a remote route can't take it, as far as that shows before the link is looked at:
// nil for a video that its YouTube app is given, and for a link to be handed over as it is.
func (it item) away(kind string, cast bool) error {
	switch {
	case forApp(it, cast):
		return nil
	case it.Kind != "url" || it.Transcode || it.Audio:
		return route.ErrMedia
	case youtubeVideo(it.Src) == "":
		return nil
	case device.About(kind).YouTube:
		return errAwayYouTube
	}
	return route.ErrMedia
}

// lookUpFile is lookUp for a TV, at this address, that fetches the link by itself: whether it leads straight to a video
// or music file, and of what type. It's asked for from here once, by the relay's rules.
func (p *preparer) lookUpFile(ctx context.Context, link, tv string) (*found, error) {
	if demomode.Active() != nil {
		return nil, demomode.ErrOutside
	}
	u, err := url.Parse(link)
	if err != nil {
		return nil, errors.New("couldn't read the link's address")
	}
	page := p.visit(ctx, link)
	if page.missed && looksAtHome(u.Hostname()) { // a server at home that was asleep is up by now
		page = p.visit(ctx, link)
	}
	if onlyHere(u, page, tv) {
		return nil, route.ErrMedia
	}
	f := &found{Link: &Link{Title: fileTitle(u)}, page: page}
	limited, stop := context.WithTimeout(ctx, 15*time.Second)
	defer stop()
	got, err := newRelay("", Media{URL: link}, page, p.relayPort()).fetch(limited, http.MethodGet, link, true, "bytes=0-", func(string, string) {})
	var code statusError
	switch {
	case ctx.Err() != nil:
		if err == nil {
			got.close()
		}
		return nil, ctx.Err()
	case err != nil && (page.missed || errors.Is(err, errBadUpstream)):
		// It doesn't answer here. The TV may get there all the same: it's on another network, its server's perhaps
		if f.mime = fileType("", link); f.mime == "" {
			return nil, errors.New("couldn't fetch the link: its server didn't answer")
		}
		f.unseen, f.ranges = true, true
		return f, nil
	case errors.As(err, &code):
		return nil, errors.New("couldn't fetch the link: " + code.Error())
	case err != nil:
		return nil, err
	}
	defer got.close()
	said, from := got.Header.Get("Content-Type"), got.Request.URL.String()
	is, _ := sniff(got.Body)
	if is != aFile || isPlaylist(said, from) || otherList(said) {
		return nil, errAwayList
	}
	if f.mime = fileType(said, link, from); f.mime == "" {
		return nil, errAwayPage
	}
	f.endless = endless(got.Header, from)
	f.ranges = !f.endless && (got.StatusCode == http.StatusPartialContent || got.Header.Get("Accept-Ranges") == "bytes")
	return f, nil
}

// onlyHere says whether a link leads to this computer itself, which a TV away from home can't reach. (One at a
// loopback address, an emulator say, is on this computer.)
func onlyHere(link *url.URL, page *Page, tv string) bool {
	if ip, ok := netdial.Literal(tv); ok && ip.IsLoopback() {
		return false
	}
	if ip, ok := netdial.Literal(link.Hostname()); ok {
		return onThisComputer(ip)
	}
	return page.home.IsValid() && onThisComputer(page.home)
}

// otherList is whether a server says that what it sends is a list of another kind than isPlaylist's: DASH, or a radio
// station's .pls.
func otherList(said string) bool {
	said = strings.ToLower(said)
	return strings.Contains(said, "dash+xml") || strings.Contains(said, "scpls")
}

// moreMIME has the types of files that mediaMIME hasn't, as Rimokon at home doesn't send them as they are.
var moreMIME = map[string]string{".flac": "audio/flac", ".wav": "audio/wav", ".aac": "audio/aac", ".ogg": "audio/ogg", ".oga": "audio/ogg",
	".opus": "audio/ogg", ".ogv": "video/ogg", ".mpg": "video/mpeg", ".mpeg": "video/mpeg"}

// fileType is a video or music file's type, by what its server says, or else by the file's name at these addresses: a
// server that doesn't know it says application/octet-stream or text/plain. "" when it's neither.
func fileType(said string, links ...string) string {
	said, _, _ = strings.Cut(strings.ToLower(said), ";")
	said = strings.TrimSpace(said)
	switch {
	case strings.HasPrefix(said, "video/"), strings.HasPrefix(said, "audio/"):
		return said
	case said == "text/html", said == "application/xhtml+xml": // a page about it, whatever its name
		return ""
	}
	for _, link := range links {
		if u, err := url.Parse(link); err == nil {
			if mime := nameType(u.Path); mime != "" {
				return mime
			}
		}
	}
	return map[string]string{"application/ogg": "audio/ogg", "application/mp4": "video/mp4"}[said] // (the first: many a radio station)
}

// nameType is a video or music file's type by its name, "" for any other.
func nameType(name string) string {
	ext := strings.ToLower(path.Ext(name))
	return cmp.Or(mediaMIME[ext], moreMIME[ext])
}

// fileTitle is the name that a file at this address has there, without what kind of file it is: as yt-dlp calls it at
// home. "" when it has none.
func fileTitle(link *url.URL) string {
	name := path.Base(link.Path)
	if name == "." || name == "/" {
		return ""
	}
	if nameType(name) != "" {
		name = strings.TrimSuffix(name, path.Ext(name))
	}
	return textfmt.Printable(name)
}

// asItIs adds to why a TV didn't play a video, for one that it fetches by itself, what can be done about it.
func (p *queuePlayer) asItIs(why error) error {
	if p.attempt == nil || p.attempt.video == nil || p.attempt.video.itself == nil {
		return why
	}
	if p.attempt.video.itself.unseen {
		return errors.New(why.Error() + ". The link's server didn't answer this computer either: check the link")
	}
	return errors.New(why.Error() + ". The TV uses a remote route, so it has to play a link as it is. Run Rimokon at home to convert it")
}
