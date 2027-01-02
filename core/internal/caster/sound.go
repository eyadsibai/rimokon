package caster

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/py"
	"github.com/eyadsibai/rimokon/core/internal/shared/demomode"
)

// computerSound is what --audio takes for what this computer plays, and the kind of its place in the
// queue. A file of that name is queued by its whole path.
const (
	computerSound      = "desktop"
	computerSoundTitle = "This computer's sound"
)

// sound converts only the sound of these, length seconds of it (0: not known): to MP3, or to WAV for an LG. Speakers get
// it as a file, if it has a length.
func (t Target) sound(length float64, inputs ...string) *Conversion {
	c := &Conversion{Inputs: inputs, Music: true, length: length, Audio: []string{"-c:a", "libmp3lame", "-b:a", "320k", "-ar", "48000", "-ac", "2"}}
	switch {
	case t.WAV:
		c = c.asWAV()
	case t.Speakers != nil && length > 0:
		c = c.asFile(length)
	}
	return c
}

// asWAV is the same sound for an LG. The real one lists MP3, AAC and FLAC, but plays none of them as a
// stream, which has no length: it reads it all, and answers Play with 501. WAV it plays.
func (c *Conversion) asWAV() *Conversion {
	w := *c
	w.WAV, w.Audio = true, []string{"-c:a", "pcm_s16le", "-ar", "48000", "-ac", "2"}
	return &w
}

var wavTypes = []string{"audio/wav", "audio/x-wav", "audio/wave"}

// listable is the music that goes as it is to a DLNA TV that lists its type: its extension, container and
// codec have to agree, as its type says no more than the container. The real LG listed all of these, and
// played and jumped in each. Opus it took for Vorbis, and never started.
var listable = []struct {
	ext, format string
	codecs      []string
	types       []string // what TVs call it
}{
	{".flac", "flac", []string{"flac"}, []string{"audio/flac", "audio/x-flac"}},
	{".wav", "wav", []string{"pcm_s16le", "pcm_s24le"}, wavTypes},
	{".ogg", "ogg", []string{"vorbis"}, []string{"audio/ogg", "audio/x-ogg", "application/ogg"}},
	{".oga", "ogg", []string{"vorbis"}, []string{"audio/ogg", "audio/x-ogg", "application/ogg"}},
	{".aac", "aac", []string{"aac"}, []string{"audio/aac", "audio/x-aac", "audio/vnd.dlna.adts"}},
	{".wma", "asf", []string{"wmav2"}, []string{"audio/x-ms-wma", "audio/wma"}},
}

// listedAs is the type that a TV lists this music file under, by the types it plays; "" when it lists
// none, or the file isn't one to send as it is.
func (i Info) listedAs(path string, plays []string) string {
	_, ext := py.Splitext(path)
	for _, m := range listable {
		if m.ext != py.Lower(ext) || m.format != i.Format || !slices.Contains(m.codecs, i.first("audio").Codec) {
			continue
		}
		for _, kind := range m.types {
			if slices.Contains(plays, kind) {
				return kind
			}
		}
		if slices.Contains(plays, "*") || slices.Contains(plays, "audio/*") {
			return m.types[0]
		}
	}
	return ""
}

// mayBeListed is whether a TV could list it: only the TV can tell.
func (i Info) mayBeListed(path string) bool { return i.listedAs(path, []string{"*"}) != "" }

// playedAs is the type that speakers play this music file as, "" when they can't play it as it is.
func (i Info) playedAs(path string, f *device.SpeakerFormats) string {
	if a := i.first("audio"); a.Rate > f.Rate || a.Channels > f.Channels {
		return ""
	}
	if i.directMusic(path) {
		if mime := MIME(path); slices.Contains(f.Types, mime) {
			return mime
		}
		return ""
	}
	return i.listedAs(path, f.Types)
}

// ResolveSound is ResolveLink for the sound alone.
func ResolveSound(ctx context.Context, url string) (*Link, error) {
	l, err := resolveBest(ctx, url, soundFormat)
	if err != nil {
		return nil, err
	}
	if l.silent {
		return nil, &Error{"there's no sound at the link", "there's no sound at the link"}
	}
	l.qualityNotice = "" // it's of the picture
	return l, nil
}

func soundFormat(noDASH bool) string {
	filter := ""
	if noDASH {
		filter = notDASH
	}
	return "ba[acodec^=mp4a]" + filter + "/ba" + filter + "/b" + filter
}

// endless is whether a server gave no length for what it sends: a radio station's stream. A playlist's
// own length isn't its media's, so that counts as endless too.
func endless(answer http.Header, address string) bool {
	return isPlaylist(answer.Get("Content-Type"), address) || answer.Get("Content-Length") == ""
}

var errMacSound = errors.New("this computer's sound can't be cast from a Mac yet; play the music's file or link instead")

var errNoComputerSound = &Error{"can't get this computer's sound: is PipeWire or PulseAudio running?", "can't get this computer's sound"}

// soundTaker is the ffmpeg that can take in what this computer plays: the first on the PATH that was
// built for it. Nix's own, which comes first there, wasn't.
func soundTaker(ctx context.Context) (string, error) {
	if demomode.Active() != nil {
		return "", demomode.ErrOutside
	}
	if runtime.GOOS == "darwin" {
		return "", errMacSound
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		path, err := exec.LookPath(filepath.Join(dir, "ffmpeg"))
		if err != nil {
			continue
		}
		if r, err := run(ctx, 5*time.Second, "", path, "-hide_banner", "-h", "demuxer=pulse"); err == nil && strings.Contains(r.out, "Demuxer pulse") {
			return path, nil
		}
	}
	return "", errors.New("this computer's ffmpeg can't take in its sound; install one with PulseAudio input")
}

// computer is what this computer plays, from the monitor of whichever output it uses. Only ffmpeg has
// it, on its way to the TV.
func (p *preparer) computer(ctx context.Context, target Target) (*prepared, error) {
	ffmpeg, err := soundTaker(ctx)
	if err != nil {
		return nil, err
	}
	c := target.sound(0, "@DEFAULT_MONITOR@")
	c.Program, c.From, c.Live = ffmpeg, []string{"-f", "pulse", "-name", "Rimokon"}, true
	return &prepared{convert: c}, nil
}

// gaveUp is why ffmpeg couldn't go on, once it has: got is whether the TV had any of it. This
// computer's sound that has gone away is over, as a song is.
func gaveUp(kind string, got bool, s *Server) *Error {
	switch {
	case kind != computerSound:
		return s.Refused()
	case !got:
		return errNoComputerSound
	}
	return nil
}
