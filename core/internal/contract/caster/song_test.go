//go:build linux || darwin

package caster

import (
	"bufio"
	"bytes"
	"encoding/xml"
	"fmt"
	"image/jpeg"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// song is a music file's probe with these tags, which ffprobe says of the file, and of an Ogg's sound.
func song(format, codec string, tags object) object {
	info := musicProbe(format, codec)
	of := info["format"].(object)
	if format == "ogg" {
		of = info["streams"].([]object)[0]
	}
	of["tags"] = tags
	return info
}

// withCover is the same file with a picture in it, which ffprobe lists as a video stream.
func withCover(info object) object {
	return mediaMore(info, object{"index": 2, "codec_type": "video", "codec_name": "png", "disposition": object{"attached_pic": 1}})
}

var itsTags = object{"title": "Rock & <Roll>", "artist": "An artist", "album": "The album"}

const itsPicture = "the picture"

// told is what a DLNA TV was told of the song that it got last.
type told struct {
	Item struct {
		Title   string `xml:"http://purl.org/dc/elements/1.1/ title"`
		Creator string `xml:"http://purl.org/dc/elements/1.1/ creator"`
		Class   string `xml:"urn:schemas-upnp-org:metadata-1-0/upnp/ class"`
		Artist  string `xml:"urn:schemas-upnp-org:metadata-1-0/upnp/ artist"`
		Album   string `xml:"urn:schemas-upnp-org:metadata-1-0/upnp/ album"`
		Cover   struct {
			Address string `xml:",chardata"`
			Profile string `xml:"urn:schemas-dlna-org:metadata-1-0/ profileID,attr"`
		} `xml:"urn:schemas-upnp-org:metadata-1-0/upnp/ albumArtURI"`
	} `xml:"item"`
}

func (f *fixture) told() (t told) {
	f.t.Helper()
	if err := xml.Unmarshal([]byte(f.metadata()), &t); err != nil {
		f.t.Fatalf("%v in what the TV was told: %s", err, f.metadata())
	}
	return t
}

// fetchesCover has the device at this address fetch the song's cover, and a stranger try to.
func (f *fixture) fetchesCover(address, by string) (path string) {
	f.t.Helper()
	u, err := url.Parse(address)
	must(f.t, err)
	code, headers, got := f.mediaRequest(u.Path, by, "GET", 0)
	mediaEqual(f.t, []any{code, headers.Get("Content-Type"), string(got)}, []any{200, "image/jpeg", itsPicture})
	if !contract.OneLoopback() {
		mediaEqual(f.t, f.strangerGets(u.Path), 403)
	}
	return u.Path
}

// strangerGets is the answer to a device that isn't one of the TVs.
func (f *fixture) strangerGets(path string) int {
	f.t.Helper()
	c := f.mediaConn("127.9.8.7")
	defer c.Close()
	_, err := fmt.Fprintf(c, "GET %s HTTP/1.1\r\nHost: 127.0.0.1:%d\r\n\r\n", path, f.port)
	must(f.t, err)
	r, err := http.ReadResponse(bufio.NewReader(c), nil)
	must(f.t, err)
	defer r.Body.Close()
	return r.StatusCode
}

// coverRuns is what each run of ffmpeg for a cover read, and which picture of that.
func (f *fixture) coverRuns() (runs [][]string) {
	f.t.Helper()
	for _, run := range f.toolRuns("ffmpeg") {
		if args := mediaArgs(f.t, run); filepath.Base(args[len(args)-1]) == "cover.jpg" {
			runs = append(runs, []string{args[slices.Index(args, "-i")+1], args[slices.Index(args, "-map")+1]})
		}
	}
	return runs
}

// The TV is told a song's own title, who it's by, its album and where its cover is, whether the file goes
// as it is or is converted.
func TestSongOnADLNATV(t *testing.T) {
	for _, c := range []struct{ file, format, codec, mode string }{
		{"01.mp3", "mp3", "mp3", "direct"}, {"01.flac", "flac", "flac", "stream"},
	} {
		t.Run(c.mode, func(t *testing.T) {
			f := newFixture(t)
			f.setPlan(object{"cover": itsPicture})
			file := f.video(c.file, nil, withCover(song(c.format, c.codec, itsTags)))
			f.ok("play", file)
			st := f.until(object{"state": "playing"})
			mediaEqual(t, []any{st["mode"], st["title"], st["artist"], st["album"]}, []any{c.mode, "Rock & <Roll>", "An artist", "The album"})
			it := f.told().Item
			mediaEqual(t, []string{it.Title, it.Creator, it.Artist, it.Album, it.Class, it.Cover.Profile},
				[]string{"Rock & <Roll>", "An artist", "An artist", "The album", "object.item.audioItem.musicTrack", "JPEG_SM"})
			mediaEqual(t, f.coverRuns(), [][]string{{file, "0:2"}})
			f.fetchesCover(it.Cover.Address, f.tv.Host())
			if log := f.daemonLog() + f.rimokonText(); strings.Contains(log, "An artist") || strings.Contains(log, "Rock") {
				t.Errorf("the log says what was played: %s", log)
			}
		})
	}
}

// A Google Cast device gets them too, as those of a song.
func TestSongOnACastDevice(t *testing.T) {
	for _, c := range []struct{ file, format, codec, mode string }{
		{"01.m4a", mediaMP4, "aac", "direct"}, {"01.ogg", "ogg", "vorbis", "stream"},
	} {
		t.Run(c.mode, func(t *testing.T) {
			f, sim := newCastFixture(t)
			f.setPlan(object{"cover": itsPicture})
			f.ok("play", f.video(c.file, nil, withCover(song(c.format, c.codec, itsTags))))
			st := f.until(object{"state": "playing"})
			mediaEqual(t, []any{st["mode"], st["title"], st["artist"], st["album"]}, []any{c.mode, "Rock & <Roll>", "An artist", "The album"})
			is := obj(castMedia(t, sim)["metadata"])
			mediaEqual(t, subset(is, "metadataType", "title", "artist", "albumName"),
				object{"metadataType": 3, "title": "Rock & <Roll>", "artist": "An artist", "albumName": "The album"})
			images := list(is["images"])
			if len(images) != 1 {
				t.Fatalf("its pictures are %v", images)
			}
			f.fetchesCover(text(obj(images[0])["url"]), sim.Host())
		})
	}
}

// Without a picture in the file, the one in its folder is the cover: that's how many albums have it.
func TestCoverBesideTheSong(t *testing.T) {
	f := newFixture(t)
	f.setPlan(object{"cover": itsPicture})
	first := f.video("album/01.mp3", nil, song("mp3", "mp3", itsTags))
	second := f.video("album/02.flac", nil, withCover(song("flac", "flac", object{"title": "The next song"})))
	picture := f.video("album/Folder.JPG", []byte("a picture"), nil)
	f.ok("play", filepath.Dir(first))
	f.until(object{"state": "playing", "index": 0})
	firstCover := f.fetchesCover(f.told().Item.Cover.Address, f.tv.Host())

	// The next song has its own, and nothing of this one
	f.ok("next")
	st := f.until(object{"state": "playing", "index": 1})
	mediaEqual(t, []any{st["title"], st["artist"], st["album"]}, []any{"The next song", nil, nil})
	mediaEqual(t, f.coverRuns(), [][]string{{picture, "0:v:0"}, {second, "0:2"}})
	code, _, _ := f.get(firstCover)
	mediaEqual(t, code, 404)

	// What's known of them stays with the queue
	rows := list(st["queue"])
	mediaEqual(t, []any{obj(rows[0])["title"], obj(rows[0])["artist"], obj(rows[1])["title"], obj(rows[1])["artist"]},
		[]any{"Rock & <Roll>", "An artist", "The next song", nil})
	if out := f.cast("status").Out; !strings.Contains(out, "1. Rock & <Roll> · An artist\n") || !strings.Contains(out, "2. The next song\n") {
		t.Errorf("status says %q", out)
	}
	f.ok("quit")
	rows = list(f.status()["queue"])
	mediaEqual(t, []any{obj(rows[0])["title"], obj(rows[0])["artist"]}, []any{"Rock & <Roll>", "An artist"})
}

// A song plays whatever its tags and its picture are like. What can't be read, or isn't there, is left out.
func TestSongsWithOddTags(t *testing.T) {
	f := newFixture(t) // (its ffmpeg makes no cover: it fails at that)
	for _, c := range []struct {
		name string
		info object
		want []any // the title, the artist and the album
	}{
		{"none.mp3", withCover(song("mp3", "mp3", object{})), []any{"none.mp3", nil, nil}},
		{"empty.mp3", song("mp3", "mp3", object{"title": "  ", "artist": "", "album": "\n"}), []any{"empty.mp3", nil, nil}},
		{"capitals.mp3", song("mp3", "mp3", object{"TITLE": "The song", "ARTIST": "An artist"}), []any{"The song", "An artist", nil}},
		{"band.mp3", song("mp3", "mp3", object{"title": "The song", "album_artist": "The band"}), []any{"The song", "The band", nil}},
		{"lines.mp3", song("mp3", "mp3", object{"title": "The\x00\n song\x1b[2J "}), []any{"The song [2J", nil, nil}},
		{"odd.mp3", song("mp3", "mp3", object{"title": 7, "artist": []any{"x"}, "album": object{}}), []any{"odd.mp3", nil, nil}},
		// Arabic from before tags had Unicode, which reads as Western letters, and what was no text at all
		{"أغنية.mp3", song("mp3", "mp3", object{"title": "ÇáÃãÇßä", "artist": "ãÍãÏ ÚÈÏå", "album": "\ufffd\ufffd"}), []any{"أغنية.mp3", nil, nil}},
		{"été.mp3", song("mp3", "mp3", object{"title": "Été à Évian", "artist": "فيروز", "album": "Blåbærsyltetøy"}), []any{"Été à Évian", "فيروز", "Blåbærsyltetøy"}},
	} {
		file := f.video(c.name, nil, c.info)
		f.ok("play", file)
		st := f.until(object{"state": "playing", "src": file})
		mediaEqual(t, []any{st["title"], st["artist"], st["album"]}, c.want)
		it := f.told().Item
		mediaEqual(t, []string{it.Title, it.Artist, it.Album, it.Cover.Address}, []string{text(c.want[0]), text(c.want[1]), text(c.want[2]), ""})
	}
}

// A file may be named anything. Its TV is told XML all the same, which has no place for control characters, and a
// terminal is sent none of them.
func TestNamesWithControlCharacters(t *testing.T) {
	f := newFixture(t)
	film, music := f.video("film\x1b[2J.mp4", nil, nil), f.video("song\x1b]0;x\a\n2 أغنية.mp3", nil, musicProbe("mp3", "mp3"))
	f.ok("play", film, music)
	f.until(object{"state": "playing", "index": 0})
	mediaEqual(t, f.told().Item.Title, "film[2J.mp4")
	f.ok("next")
	f.until(object{"state": "playing", "index": 1})
	mediaEqual(t, f.told().Item.Title, "song]0;x\n2 أغنية.mp3")
	if out := f.cast("status").Out; !strings.HasSuffix(out, "\n   1. film[2J.mp4\n▶  2. song]0;x 2 أغنية.mp3\n") || strings.ContainsAny(out, "\x1b\a") {
		t.Errorf("status says %q", out)
	}

	// A message may name the file
	f.rimokonCast("--audio", f.video("silent\x1b[2J.mp4", nil, mediaInfo(mediaMP4, "h264", ""))).Want(0, "", "")
	f.until(object{"state": "error"})
	if out := f.cast("status").Out; !strings.HasPrefix(out, "error  (there's no sound in silent[2J.mp4)\n") {
		t.Errorf("status says %q", out)
	}
}

// Each TV of several fetches the cover from where it fetches the song. It's made once.
func TestSongOnSeveralTVs(t *testing.T) {
	f := newFixture(t, "living", "bedroom")
	f.setPlan(object{"cover": itsPicture})
	file := f.video("01.flac", nil, withCover(song("flac", "flac", itsTags)))
	f.ok("play", file, "--all")
	f.groupStates(object{"living": "playing", "bedroom": "playing"})
	st := f.status()
	mediaEqual(t, []any{st["title"], st["artist"], st["album"]}, []any{"Rock & <Roll>", "An artist", "The album"})
	mediaEqual(t, obj(list(st["queue"])[0])["artist"], "An artist")
	it := f.told().Item
	mediaEqual(t, []string{it.Title, it.Artist}, []string{"Rock & <Roll>", "An artist"})
	for _, tv := range f.tvs {
		f.fetchesCover(it.Cover.Address, tv.Host())
	}
	mediaEqual(t, f.coverRuns(), [][]string{{file, "0:2"}})
}

// An LG gets them with what it plays as it is, and with the sound that's converted for it.
func TestSongOnALG(t *testing.T) {
	f, sim := soundLG(t, "")
	f.setPlan(object{"cover": itsPicture, "stream": object{"hold": true}})
	for _, c := range []struct{ file, format, codec, mode string }{{"01.flac", "flac", "flac", "direct"}, {"02.opus", "ogg", "opus", "stream"}} {
		f.ok("play", f.video(c.file, nil, withCover(song(c.format, c.codec, object{"title": "Song " + c.file, "artist": "An artist"}))))
		mediaEqual(t, f.plays(sim, "Song "+c.file)[:2], []any{"playing", c.mode})
		mediaEqual(t, f.status()["artist"], "An artist")
	}
}

// The real tools read the tags and the picture of a real file, its own or the one beside it, and the TV gets
// a JPEG of a size that DLNA has a name for.
func TestSongWithRealTools(t *testing.T) {
	f := newFixture(t)
	f.realMediaTools("ffmpeg", "ffprobe")
	dir := t.TempDir()
	create := func(name string, args ...string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		out, err := f.mediaCommand("ffmpeg", slices.Concat([]string{"-v", "error"}, args, []string{path})...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v: %s", name, err, out)
		}
		return path
	}
	wide := create("wide.png", "-f", "lavfi", "-i", "testsrc=s=900x600", "-frames:v", "1")
	sine := []string{"-f", "lavfi", "-i", "sine=d=2"}
	tags := []string{"-metadata", "TITLE=The song", "-metadata", "ARTIST=An artist", "-metadata", "ALBUM=The album"}
	inside := create("inside.flac", slices.Concat(sine, []string{"-i", wide, "-map", "0:a", "-map", "1:v", "-c:v", "copy", "-disposition:v", "attached_pic"}, tags)...)
	must(t, os.Mkdir(filepath.Join(dir, "album"), 0o700))
	beside := create("album/beside.flac", slices.Concat(sine, tags)...)
	create("album/cover.png", "-f", "lavfi", "-i", "testsrc=s=300x900", "-frames:v", "1")
	for _, c := range []struct {
		file          string
		width, height int
	}{{inside, 480, 320}, {beside, 160, 480}} {
		f.ok("play", c.file)
		st := f.until(object{"state": "playing", "src": c.file})
		mediaEqual(t, []any{st["title"], st["artist"], st["album"]}, []any{"The song", "An artist", "The album"})
		u, err := url.Parse(f.told().Item.Cover.Address)
		must(t, err)
		code, headers, got := f.get(u.Path)
		mediaEqual(t, []any{code, headers.Get("Content-Type")}, []any{200, "image/jpeg"})
		size, err := jpeg.DecodeConfig(bytes.NewReader(got))
		must(t, err)
		mediaEqual(t, []int{size.Width, size.Height}, []int{c.width, c.height})
		if !bytes.Contains(got[:min(len(got), 1024)], []byte{0xFF, 0xC0}) { // not every TV shows a progressive one
			t.Error("the cover is no baseline JPEG")
		}
	}
}
