package web

import (
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
)

// A link's sound goes to just the speakers that were named, and the link only to the command's stdin. What the command
// asks first is the answer, and it's run again only with a yes to that (#139).
func TestALinkOnSpeakers(t *testing.T) {
	const question = `{"key":"0123456789ab","rooms":["kitchen","guest_bath"],"groups":true,"leaves":[],"stops":[]}`
	for _, c := range []struct {
		name, body string
		fails      string // what the command says then
		ran        string
		want       answer
		refused    string
	}{
		{name: "two", body: `{"url":"https://x.example/a.mp3?token=t","speakers":["kitchen","guest_bath"]}`,
			ran: "rimokon cast play --speakers =kitchen,=guest_bath --stdin --json < https://x.example/a.mp3?token=t", want: answer{ok: true, msg: "ok"}},
		{name: "a question", body: `{"url":"https://x.example/a.mp3","speakers":["kitchen","guest_bath"]}`, fails: question,
			ran: "rimokon cast play --speakers =kitchen,=guest_bath --stdin --json < https://x.example/a.mp3", want: answer{ok: true, data: "0123456789ab"}},
		{name: "a yes", body: `{"url":"https://x.example/a.mp3","speakers":["kitchen"],"yes":"0123456789ab"}`,
			ran: "rimokon cast play --speakers =kitchen --stdin --json --yes=0123456789ab < https://x.example/a.mp3", want: answer{ok: true, msg: "ok"}},
		{name: "a failure", body: `{"url":"https://x.example/a.mp3","speakers":["office"]}`, fails: "Rimokon can't play this on office",
			ran: "rimokon cast play --speakers =office --stdin --json < https://x.example/a.mp3", want: answer{msg: "Rimokon can't play this on office"}},
		{name: "no video", body: `{"url":"https://www.youtube.com/playlist?list=PL1","speakers":["kitchen"]}`, want: answer{msg: youtube.NoVideoText["playlist"]}},
		{name: "no speaker", body: `{"url":"https://x.example/a.mp3","speakers":[]}`, refused: "speakers must be a list of names"},
		{name: "no list", body: `{"url":"https://x.example/a.mp3","speakers":"kitchen"}`, refused: "speakers must be a list of names"},
		{name: "an option", body: `{"url":"https://x.example/a.mp3","speakers":["--all"]}`, refused: "unknown speaker"},
		{name: "two in one", body: `{"url":"https://x.example/a.mp3","speakers":["a,b"]}`, refused: "unknown speaker"},
		{name: "a yes to anything", body: `{"url":"https://x.example/a.mp3","speakers":["kitchen"],"yes":"*"}`, refused: "yes must be the key of a question"},
		{name: "no link", body: `{"url":"kitchen","speakers":["kitchen"]}`, refused: "only http and https links can be sent to the TV"},
		{name: "a song goes on", body: `{"cmd":"toggle","speakers":true}`, fails: question, ran: "cast toggle --json < ", want: answer{ok: true, data: "0123456789ab"}},
		{name: "a song goes on, with a yes", body: `{"cmd":"next","speakers":true,"yes":"0123456789ab"}`, ran: "cast next --json --yes=0123456789ab < ", want: answer{ok: true, msg: "ok"}},
		{name: "the end", body: `{"cmd":"stop","speakers":true}`, ran: "cast stop < ", want: answer{ok: true, msg: "ok"}},
		{name: "a TV's", body: `{"cmd":"toggle"}`, ran: "cast toggle < ", want: answer{ok: true, msg: "ok"}},
		{name: "louder", body: `{"cmd":"louder","speakers":true}`, ran: "cast vol up < ", want: answer{ok: true, msg: "ok"}},
		{name: "quieter", body: `{"cmd":"quieter","speakers":true}`, ran: "cast vol down < ", want: answer{ok: true, msg: "ok"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, b := newFake(t)
			var ran []string
			b.run1 = func(args []string, _ time.Duration, input string) (bool, string) {
				ran = append(ran, strings.Join(args, " ")+" < "+input)
				if c.fails != "" {
					return false, c.fails
				}
				return true, "ok"
			}
			do := b.speakers
			if strings.Contains(c.body, `"cmd"`) {
				do = b.cast
			}
			a, err := do(asked(t, c.body))
			said := ""
			if err != nil {
				said = err.Error()
			}
			if asks, _ := a.data.(object); asks != nil {
				question, _ := asks["asks"].(object)
				a.data = word(question, "key")
			}
			if said != c.refused || a != c.want || strings.Join(ran, "\n") != c.ran {
				t.Errorf("answers %+v (%q), having run %q", a, said, ran)
			}
		})
	}
}

// A page that's for one TV plays on no speakers.
func TestALinkOnSpeakersFromAPinnedPage(t *testing.T) {
	f, b := newFake(t)
	b.TV = "den"
	if _, err := b.speakers(asked(t, `{"url":"https://x.example/a.mp3","speakers":["kitchen"]}`)); err == nil || !strings.Contains(err.Error(), "pinned to den") {
		t.Errorf("answers %v", err)
	}
	if len(f.ran) > 0 {
		t.Errorf("it ran %q", f.ran)
	}
}
