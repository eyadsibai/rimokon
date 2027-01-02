package caster

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// Song is what a file's own tags say of it, "" for what they don't.
type Song struct {
	Title string
	credits
}

// credits are who a song is by, and its album.
type credits struct{ Artist, Album string }

// tell adds them to what the apps or the queue's file read: most videos have none.
func (c credits) tell(o *jsonv.Object) *jsonv.Object {
	if c.Artist != "" {
		o.Set("artist", c.Artist)
	}
	if c.Album != "" {
		o.Set("album", c.Album)
	}
	return o
}

// songOf reads the tags that ffprobe gives. Their names come as the file has them: "TITLE" in many a FLAC.
func songOf(tags *jsonv.Object) Song {
	said := map[string]string{}
	if tags != nil {
		for _, name := range tags.Keys {
			said[strings.ToLower(name)] = tagText(tags.Get(name))
		}
	}
	return Song{said["title"], credits{cmp.Or(said["artist"], said["album_artist"]), said["album"]}}
}

// tagText is a tag to show, on one line. Older tags don't say which alphabet theirs is, and then Arabic or
// Russian is read as Western letters ("ÇáÃãÇßä"): one that's mostly those, or has what was no text, is none.
func tagText(v any) string {
	s := strings.Join(strings.FieldsFunc(text(v), func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	letters, accented := 0, 0
	for _, r := range s {
		if r == utf8.RuneError {
			return ""
		}
		if unicode.IsLetter(r) {
			letters++
			if r >= 0x80 && r <= 0xFF {
				accented++
			}
		}
	}
	if accented >= 3 && 2*accented > letters {
		return ""
	}
	return textfmt.Head(s, 300)
}

// coverTime is how long a song may wait for its picture (a var for the tests).
var coverTime = 5 * time.Second

// makeCover makes a JPEG of a song's picture in dir, no larger than the TV shows: of the one in the file, else
// of the one beside it. "" when there's none that can be read: the song plays without.
func makeCover(ctx context.Context, song string, info Info, cast bool, dir string) string {
	side := 480 // the most that a TV's small picture may have (DLNA's JPEG_SM)
	if cast {
		side = 720 // a Cast device shows no more
	}
	ctx, cancel := context.WithTimeout(ctx, coverTime)
	defer cancel()
	out := filepath.Join(dir, "cover.jpg")
	for _, from := range coversOf(song, info) {
		r, err := run(ctx, coverTime, "", "ffmpeg", "-nostdin", "-v", "error", "-y", "-protocol_whitelist", "file", "-i", from.file,
			"-map", from.stream, "-frames:v", "1", "-vf", fmt.Sprintf("scale=w='min(%d,iw)':h='min(%d,ih)':"+
				"force_original_aspect_ratio=decrease,format=yuvj420p", side, side), "-q:v", "3", out)
		if st, gone := os.Stat(out); err == nil && r.code == 0 && gone == nil && st.Size() > 0 {
			return out
		}
	}
	return ""
}

// picture is a stream of a file, as ffmpeg names it.
type picture struct{ file, stream string }

// coversOf are the pictures that a song may have, the likeliest first.
func coversOf(song string, info Info) (all []picture) {
	for _, s := range info.Streams {
		if s.Type == "video" && s.AttachedPicture {
			all = append(all, picture{song, fmt.Sprintf("0:%d", s.Index)})
			break // the others are of its back, or its band
		}
	}
	dir := filepath.Dir(song)
	entries, _ := os.ReadDir(dir) // a folder that can't be read has none
	for _, name := range []string{"cover", "folder", "front"} {
		for _, ext := range []string{".jpg", ".jpeg", ".png"} {
			for _, e := range entries {
				path := filepath.Join(dir, e.Name())
				if !strings.EqualFold(e.Name(), name+ext) {
					continue
				}
				if st, err := os.Stat(path); err == nil && st.Mode().IsRegular() {
					all = append(all, picture{path, "0:v:0"})
				}
			}
		}
	}
	return all
}
