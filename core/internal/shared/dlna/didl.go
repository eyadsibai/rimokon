package dlna

import (
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// escape is a text as XML holds it. That's without control characters, which it can't hold at all: a file may have them
// in its name, and a TV would refuse everything that it's told.
func escape(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' && r != '\t' && r != '\n' && r != '\r' || r == 0xFFFE || r == 0xFFFF {
			return -1
		}
		return r // U+FFFD for what's no text
	}, s)
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// truncateUTF8 keeps a title under ~128 bytes of UTF-8: LG's player ignores longer ones.
func truncateUTF8(text string, max int) string {
	if len(text) <= max {
		return text
	}
	return textfmt.RStrip(textfmt.DecodeIgnore([]byte(text[:max-3]))) + "…"
}

// didlVideo is what a TV is told of a video or a song; protocol is how it's sent.
func didlVideo(v Video, protocol string) string {
	class := "object.item.videoItem"
	if strings.HasPrefix(protocol, "http-get:*:audio/") {
		class = "object.item.audioItem"
	}
	song := didlSong(v)
	if song != "" {
		class = "object.item.audioItem.musicTrack"
	}
	sub := ""
	if v.Subs != "" {
		sub = `<res protocolInfo="http-get:*:text/srt:*">` + escape(v.Subs) + `</res>` +
			`<sec:CaptionInfoEx sec:type="srt">` + escape(v.Subs) + `</sec:CaptionInfoEx>`
	}
	return `<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" ` +
		`xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/" ` +
		`xmlns:sec="http://www.sec.co.kr/">` +
		`<item id="0" parentID="-1" restricted="1"><dc:title>` + escape(truncateUTF8(v.Title, 110)) + `</dc:title>` +
		`<upnp:class>` + class + `</upnp:class>` + song +
		`<res protocolInfo="` + protocol + `">` + escape(v.URL) + `</res>` + sub + `</item></DIDL-Lite>`
}

// didlSong is what makes it a song: who it's by, its album and its picture, "" for none of them. Who it's by
// is said twice, as media servers do: TVs differ in which of the two they show.
func didlSong(v Video) string {
	said := ""
	for _, tag := range []struct{ name, text string }{{"dc:creator", v.Artist}, {"upnp:artist", v.Artist}, {"upnp:album", v.Album}} {
		if tag.text != "" {
			said += `<` + tag.name + `>` + escape(truncateUTF8(tag.text, 110)) + `</` + tag.name + `>`
		}
	}
	if v.Cover != "" { // (of the size that DLNA calls small)
		said += `<upnp:albumArtURI xmlns:dlna="urn:schemas-dlna-org:metadata-1-0/" dlna:profileID="JPEG_SM">` + escape(v.Cover) + `</upnp:albumArtURI>`
	}
	return said
}
