package web

import (
	"slices"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
)

// The sound of a link on one or several speakers, together (rimokon cast --speakers, #139). Before it changes who plays
// with whom, or stops what plays there, the command asks: that's the answer then, and the page gives the command again
// with a yes to just that.

// startsAgain are the commands for a cast that may have to ask, as they start it where it was.
var startsAgain = []string{"resume", "toggle", "next", "prev", "jump"}

// agreed is a yes to one question: never to whatever there may be.
var agreed = lazy.Pattern(`^[0-9a-f]{12}$`)

func (b *Rimokon) speakers(body object) (answer, error) {
	url, err := webLink(body["url"])
	if err != nil {
		return answer{}, err
	}
	named, _ := body["speakers"].([]any)
	var names []string
	for _, v := range named {
		name, _ := v.(string)
		if !nameRe.MatchString(name) {
			return answer{}, badRequest("unknown speaker")
		}
		names = append(names, "="+name)
	}
	switch {
	case len(names) == 0:
		return answer{}, badRequest("speakers must be a list of names")
	case b.TV != "":
		return answer{}, b.pinned()
	case youtube.LinkRe.MatchString(url) && youtube.VideoID(url) == "":
		return answer{msg: youtube.NoVideo(url)}, nil
	}
	return b.orAsk(b.argv("", "cast", "play", "--speakers", strings.Join(names, ","), "--stdin"), body, castTimeout, url)
}

// orAsk runs a cast command for speakers. Its answer may be what has to be said yes to first.
func (b *Rimokon) orAsk(argv []string, body object, timeout time.Duration, input string) (answer, error) {
	argv = append(slices.Clip(argv), "--json")
	if yes, given := body["yes"]; given {
		key, _ := yes.(string)
		if !agreed.MatchString(key) {
			return answer{}, badRequest("yes must be the key of a question")
		}
		argv = append(argv, "--yes="+key)
	}
	defer b.beginChange()()
	ok, out := b.run(argv, timeout, input)
	if !ok {
		v, _ := parse([]byte(out))
		if question, _ := v.(object); word(question, "key") != "" {
			return answer{ok: true, data: object{"asks": question}}, nil
		}
	}
	return ran(ok, out)
}
