package shows

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

const (
	uuid1 = "e878689c-487f-4041-bd45-cc4551f0a2e5"
	gti   = "amzn1.dv.gti.1f1322dd-9340-4847-81b9-cb81fb6b5cf0"
	list  = "PLrAXtmErZgOeiKm4sgNOknGvNjby9efdf"
)

// What the browser's address bar and the Share buttons hold, and what a paste brings along. The forms are
// from the paths that each service tells phones its app opens, Wikidata's identifiers and links that
// people have published (2 January 2027: docs/design/saved-shows-756.md). The numbers needn't exist.
func TestShowLinksAsPeopleCopyThem(t *testing.T) {
	for link, want := range map[string]Title{
		"https://www.netflix.com/sa-en/title/81411100":     {"Netflix", "81411100"},
		"https://www.netflix.com/sa/title/81411100":        {"Netflix", "81411100"},
		"https://www.netflix.com/eg-ar/title/81411100?s=a": {"Netflix", "81411100"},
		"https://WWW.Netflix.com/title/81411100/":          {"Netflix", "81411100"},
		" https://www.netflix.com/title/81411100 \r":       {"Netflix", "81411100"},
		// A title opens over the page you were on, and the address keeps that page's name
		"https://www.netflix.com/browse?jbv=81254224":                        {"Netflix", "81254224"},
		"https://www.netflix.com/browse?jbv=80057883&jbp=0&jbr=2":            {"Netflix", "80057883"},
		"https://www.netflix.com/browse/genre/83?so=su&jbv=80057883":         {"Netflix", "80057883"},
		"https://www.netflix.com/browse/my-list?jbv=81021245":                {"Netflix", "81021245"},
		"https://www.netflix.com/search?q=a%20private%20search&jbv=80200575": {"Netflix", "80200575"},
		"https://www.netflix.com/latest?jbv=81498621":                        {"Netflix", "81498621"},

		"https://www.youtube.com/watch?v=dQw4w9WgXcQ&pp=ygU%3D":                        {"YouTube", "dQw4w9WgXcQ"},
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ&list=" + list + "&index=3":        {"YouTube", "dQw4w9WgXcQ"},
		"https://youtube.com/playlist?list=" + list + "&si=marker":                     {"YouTube", "playlist/" + list},
		"https://music.youtube.com/playlist?list=OLAK5uy_kmPRjHDECIcuVwnKsx2Ng7fyNgFK": {"YouTube", "playlist/OLAK5uy_kmPRjHDECIcuVwnKsx2Ng7fyNgFK"},
		"https://www.youtube.com/embed/videoseries?si=marker&list=" + list:             {"YouTube", "playlist/" + list},

		"https://shahid.mbc.net/en/series/2024-season-1/season-864874-864875":                               {"Shahid", "season-864874-864875"},
		"https://shahid.mbc.net/ar/shows/%D8%B4%D8%A7%D9%87%D8%AF/season-49922942971968-49922942808739?a=b": {"Shahid", "season-49922942971968-49922942808739"},
		"https://shahid.mbc.net/en/player/episodes/2020-season-1-episode-1/id-874705":                       {"Shahid", "episode-874705"},
		"https://shahid.mbc.net/ar/player/movies/%D8%A7%D9%84%D8%A8%D8%A7%D8%B4%D8%A7/id-49924394247189":    {"Shahid", "movie-49924394247189"},
		"https://shahid.mbc.net/en/player/clips/Al-Zind%3A-Thi'b-Al-Assi-season-1-clip-1/id-979692":         {"Shahid", "clip-979692"},

		"https://www.primevideo.com/-/ar/detail/0ABCDEFGHIJKLMNOPQRSTUVWXY/ref=atv_hm":              {"Prime Video", "0ABCDEFGHIJKLMNOPQRSTUVWXY"},
		"https://www.primevideo.com/detail/0ABCDEFGHIJKLMNOPQRSTUVWXY/ref=atv_hm_hom_c_1":           {"Prime Video", "0ABCDEFGHIJKLMNOPQRSTUVWXY"},
		"https://www.primevideo.com/region/eu/detail/0ABCDEFGHIJKLMNOPQRSTUVWXY/ref=atv_hm_hom_c_1": {"Prime Video", "0ABCDEFGHIJKLMNOPQRSTUVWXY"},
		"https://www.primevideo.com/detail/0ABCDEFGHIJKLMNOPQRSTUVWXY?ref_=atv_dp_share_cu_r":       {"Prime Video", "0ABCDEFGHIJKLMNOPQRSTUVWXY"},
		"https://www.primevideo.com/detail/" + gti:                                                  {"Prime Video", gti},
		"https://app.primevideo.com/detail?gti=" + gti + "&territory=SA&ref_=share_ios_movie&r=web": {"Prime Video", gti},
		"https://app.primevideo.com/watch?gti=" + gti:                                               {"Prime Video", gti},
		"https://watch.amazon.com/detail?gti=" + gti + "&territory=US&ref_=share_ios_season&r=web":  {"Prime Video", gti},
		"https://watch.amazon.co.jp/detail?gti=" + gti + "&ref_=atv_dp_share_mv&r=web":              {"Prime Video", gti},
		"https://watch.amazon.com/detail?asin=B085MDH3Y3&territory=US&ref_=share_ios_movie&r=web":   {"Prime Video", "B085MDH3Y3"},
		"https://www.amazon.com/gp/video/detail/B0DMQHHBBY?ref_=atv_dp_share_cu_r":                  {"Prime Video", "B0DMQHHBBY"},
		"https://www.amazon.co.uk/gp/video/detail/B0GZDXP4H9/ref=atv_dp_share":                      {"Prime Video", "B0GZDXP4H9"},
		"https://www.amazon.de/-/en/gp/video/detail/B09NF4YDYC/":                                    {"Prime Video", "B09NF4YDYC"},
		"https://www.amazon.de/gp/video/detail/" + gti + "/ref=atv_hm":                              {"Prime Video", gti},
		// What Prime Video tells film makers to hand out. A shop's page looks the same: then only the app opens
		"https://www.amazon.co.jp/dp/B0DMQHHBBY":                   {"Prime Video", "B0DMQHHBBY"},
		"https://www.amazon.com/Some-Season-1/dp/B07QQQ52B3?ref=x": {"Prime Video", "B07QQQ52B3"},

		"https://www.disneyplus.com/browse/entity-" + uuid1 + "?sharesource=iOS": {"Disney+", "entity-" + uuid1},
		"https://www.disneyplus.com/en-gb/browse/entity-" + uuid1:                {"Disney+", "entity-" + uuid1},
		"https://www.disneyplus.com/play/" + uuid1:                               {"Disney+", "play/" + uuid1},
		"https://www.disneyplus.com/es-419/play/" + uuid1:                        {"Disney+", "play/" + uuid1},
		"https://www.disneyplus.com/en-mx/series/bluey/1xy9TAOQ0M3r":             {"Disney+", "series/1xy9TAOQ0M3r"},
		"https://www.disneyplus.com/movies/a-film/7X592hsrOB4X":                  {"Disney+", "movies/7X592hsrOB4X"},
		"https://www.disneyplus.com/ar/video/" + uuid1:                           {"Disney+", uuid1},

		"https://watch.plex.tv/en-GB/show/the-office-us":                  {"Plex", "show/the-office-us"},
		"https://watch.plex.tv/movie/the-office-us?a=b":                   {"Plex", "movie/the-office-us"},
		"https://watch.plex.tv/show/the-office-us/season/9":               {"Plex", "show/the-office-us/season/9"},
		"https://watch.plex.tv/de/show/the-office-us/season/1/episode/12": {"Plex", "show/the-office-us/season/1/episode/12"},

		// A phone's Share button copies words too. Nothing is taken from them
		"Hey I'm watching The Boys. Check it out now on Prime Video! https://app.primevideo.com/detail?gti=" + gti + "&r=web": {"Prime Video", gti},
		"شاهد قلبي على نتفليكس https://www.netflix.com/title/81411100?s=i&trkid=1&vlang=ar":                                   {"Netflix", "81411100"},
	} {
		if got, err := Parse(link, ""); err != nil || got != want || !got.Valid() {
			t.Errorf("%q: %+v, %v", link, got, err)
		}
	}
}

// In a message, a bracket, a full stop or a word can touch the link, and marks that nobody sees can be round
// it, above all in Arabic. None of it is the link's. The same link twice is one link.
func TestShowLinksWithoutWhatTouchesThem(t *testing.T) {
	const link = "https://www.netflix.com/title/81411100"
	for _, paste := range []string{
		"\u200f" + link, link + "\u200f", "\u2067" + link + "\u2069", "\ufeff" + link, link + "\u200b", "شاهد\u200f:\u2068" + link + "?s=i\u2069.",
		"شاهد على نتفليكس:" + link, link + "،", link + "؟", "«" + link + "»", "「" + link + "」。",
		"(" + link + ")", "<" + link + ">", `"` + link + `"`, "`" + link + "`", "*" + link + "*", "[A series](" + link + ").", link + ".", link + "?s=i,", "Link:" + link + "!",
		"a series\t" + link, link + "\t", link + " <" + link + ">", link + "<" + link + ">", link + " " + link + ".",
		"👇" + link + "👍🏽", link + "❤️", link + "?s=شاهد", link + "شاهد",
	} {
		if got, err := Parse(paste, ""); err != nil || got != (Title{"Netflix", "81411100"}) {
			t.Errorf("%q: %+v, %v", paste, got, err)
		}
	}
	// What an ID can end in is the ID's
	for paste, id := range map[string]string{
		"(https://youtu.be/dQw4w9WgXc-)": "dQw4w9WgXc-", "https://youtu.be/dQw4w9WgXc_.": "dQw4w9WgXc_", "https://www.youtube.com/watch?v=dQw4w9WgXc_": "dQw4w9WgXc_",
		"https://www.youtube.com/playlist?list=" + list[:33] + "-": "playlist/" + list[:33] + "-",
	} {
		if got, err := Parse(paste, ""); err != nil || got != (Title{"YouTube", id}) {
			t.Errorf("%q: %+v, %v", paste, got, err)
		}
	}
}

// A link that was cut short to show it has lost the end of its number, which is then another title's.
func TestShowLinksThatWereCutShortNameNoTitle(t *testing.T) {
	for _, paste := range []string{"https://www.netflix.com/title/8141…", "https://www.netflix.com/title/8141...", "(https://www.netflix.com/title/8141…)", "https://www.netflix.com/title/8141..." + "\u200f"} {
		if got, err := Parse(paste, ""); err == nil {
			t.Errorf("%q became %+v", paste, got)
		}
	}
}

// Nothing but the ID goes on, whatever the link has around it.
func TestShowLinksThatPretend(t *testing.T) {
	for _, link := range []string{
		"https://www.netflix.com/xx-yy/zz/title/81411100", "https://www.netflix.com/browse/title/81411100", "https://www.netflix.com/../title/81411100",
		"https://www.netflix.com/title/%38%2e%2e", "https://www.netflix.com/title/٨١٤١١١٠٠", "https://www.netflix.com/title/81411100%0a", "https://www.netflix.com/title/81411100%00",
		"https://www.netflix.com%2f@evil.example/title/1", "https://www.netflix.com\\@evil.example/title/1", "https://nеtflix.com/title/1", "https://evil.example#https://www.netflix.com/title/1",
		"//www.netflix.com/title/1", "market://launch?id=com.netflix.ninja", "https://youtu.be/dQw4w9WgXc'", "https://youtu.be/dQw4w9WgXc$",
		"https://youtu.be/-Qw4w9WgXcQ%20-n", "https://www.primevideo.com/region/eu/x/detail/0ABCDEFGHIJKLMNOPQRSTUVWXY", "https://watch.plex.tv/movie/a%5Cb",

		"https://www.netflix.com/browse", "https://www.netflix.com/browse?jbv=", "https://www.netflix.com/browse?jbv=1&jbv=2", "https://www.netflix.com/browse?jbv=1%2F2", "https://www.netflix.com/browse?jbv=1;x",
		"https://www.netflix.com/YourAccount?jbv=81411100", "https://evil.example/browse?jbv=81411100",
		// Your own list, which the same words name for everybody, and a channel that's live
		"https://www.youtube.com/playlist?list=WL", "https://www.youtube.com/playlist?list=LL", "https://www.youtube.com/playlist", "https://www.youtube.com/playlist?list=" + list + "&list=" + list,
		"https://www.youtube.com/playlist?list=" + list + "%2F", "https://www.youtube.com/embed/videoseries", "https://www.youtube.com/embed/live_stream?channel=UC_x5XG1OV2P6uZZ5FSM9Ttw", "https://youtu.be/playlist?list=" + list,
		"https://shahid.mbc.net/en/series/x/season-1", "https://shahid.mbc.net/en/series/x/season-1-2-3", "https://shahid.mbc.net/en/player/episodes/x/874705", "https://shahid.mbc.net/en/player/livestream/x/id-1",
		"https://shahid.mbc.net/en/player/episodes/x/id-1%2F", "https://shahid.mbc.net/en/livestream/MBC1/livechannel-387238",
		"https://app.primevideo.com/detail", "https://app.primevideo.com/detail?gti=amzn1.dv.gti.short", "https://app.primevideo.com/detail?gti=" + gti + "&gti=" + gti, "https://app.primevideo.com/detail?gti=" + gti + "%0a",
		"https://app.primevideo.com/collections?gti=" + gti, "https://watch.amazon.com.evil.example/detail?gti=" + gti, "https://evil.amazon.com/detail?gti=" + gti, "https://www.amazon.com/dp/B0DMQHHBBY/x/y", "https://www.amazon.com/dp/reviews", "https://www.amazon.com/",
		"https://www.amazon.com/gp/product/B0DMQHHBBY", "https://www.amazon.example/gp/video/detail/B0DMQHHBBY",
		"https://www.disneyplus.com/browse/page-" + uuid1, "https://www.disneyplus.com/browse/" + uuid1, "https://www.disneyplus.com/browse/entity-", "https://www.disneyplus.com/series/bluey", "https://www.disneyplus.com/series/bluey/short",
		"https://www.disneyplus.com/play/" + uuid1 + "/x", "https://press.disneyplus.com/movies/a-film/7X592hsrOB4X",
		"https://watch.plex.tv/the-office-us", "https://watch.plex.tv/show/the-office-us/season", "https://watch.plex.tv/movie/the-film/season/1", "https://watch.plex.tv/show/a/season/1/episode/x", "https://watch.plex.tv/live-tv",
		// Which of two links was meant isn't known
		"https://www.netflix.com/title/1 https://www.netflix.com/title/2", "see https://evil.example/ https://www.netflix.com/title/1",
	} {
		if got, err := Parse(link, ""); err == nil || got != (Title{}) {
			t.Errorf("%q became %+v", link, got)
		}
	}
	for _, kind := range []string{"movie:movie", "movie&x=1", ":", "Movie", " movie"} {
		if got, err := Parse("https://www.netflix.com/title/81411100", kind); err == nil {
			t.Errorf("kind %q became %+v", kind, got)
		}
	}
}

// Some apps are asked in another way for a film, a series and an episode. Only the owner can say which one
// a bare number is. A link that names a page of its own kind takes none.
func TestOnlyALinkThatDoesntSayItsKindTakesOne(t *testing.T) {
	for link, kinds := range map[string][]string{
		"https://www.netflix.com/title/81411100":            {"movie", "series", "episode"},
		"https://www.netflix.com/browse?jbv=81411100":       {"movie", "series", "episode"},
		"https://www.disneyplus.com/video/" + uuid1:         {"movie"},
		"https://www.disneyplus.com/browse/entity-" + uuid1: nil,
		"https://www.disneyplus.com/play/" + uuid1:          nil,
		"https://www.youtube.com/playlist?list=" + list:     nil,
		"https://youtu.be/dQw4w9WgXcQ":                      nil,
		"https://shahid.mbc.net/en/series/x/series-98765":   nil,
		"https://app.primevideo.com/detail?gti=" + gti:      nil,
		"https://watch.plex.tv/movie/x":                     nil,
	} {
		s, err := Parse(link, "")
		if err != nil || !slices.Equal(s.Kinds(), kinds) {
			t.Errorf("%s takes %q, %v; want %q", link, s.Kinds(), err, kinds)
		}
		for _, kind := range []string{"movie", "series", "episode"} {
			said, err := Parse(link, kind)
			if takes := slices.Contains(kinds, kind); takes != (err == nil) || takes && (said.ID != kind+":"+s.ID || said != s.As(kind) || said.Kinds() != nil) {
				t.Errorf("%s as a %s: %+v, %v", link, kind, said, err)
			} else if err != nil && !strings.Contains(err.Error(), "--kind") {
				t.Errorf("%s as a %s: %v", link, kind, err)
			}
		}
	}
}

// A paste with no link at all is told from a wrong link: the link may be on the next line.
func TestAPasteWithoutALinkIsSaidToHaveNone(t *testing.T) {
	for paste, none := range map[string]bool{
		"Hey I'm watching The Boys. Check it out now on Prime Video!": true, "www.netflix.com/title/81411100": true,
		"https://example.com/": false, "http://www.netflix.com/title/81411100": false, "https://a.example https://b.example": false,
	} {
		if _, err := Parse(paste, ""); err == nil || errors.Is(err, ErrNoLink) != none {
			t.Errorf("%q: %v", paste, err)
		}
	}
}

func TestShowLinkErrorsNeverRepeatThePaste(t *testing.T) {
	for _, paste := range []string{"SECRET words", "https://www.netflix.com/title/1?t=SECRET https://youtu.be/SECRET", "https://www.disneyplus.com/browse/page-SECRET", "https://youtu.be/dQw4w9WgXcQ?t=SECRET"} {
		if _, err := Parse(paste, "movie"); err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("paste of %d bytes: %v", len(paste), err)
		}
	}
}
