package web

import (
	"encoding/json"
	"maps"
	"strconv"
)

// canJump says whether the TV can be had to jump in what the open connection says plays: in a video with a
// length, and not in an ad.
func canJump(playing object) bool {
	return word(playing, "id") != "" && word(playing, "state") != "ad" && seconds(playing, "duration") > 0
}

func seconds(playing object, name string) int {
	n, _ := playing[name].(json.Number)
	secs, _ := n.Int64()
	return int(secs)
}

// jumpVideo goes ten seconds back or forward in what YouTube plays on the TV. Only the open connection knows
// where that is (followVideo). The page says which video it shows: another may be on by now.
func (b *Rimokon) jumpVideo(body object) (answer, error) {
	by, _ := body["by"].(json.Number)
	id := word(body, "id")
	if by != "10" && by != "-10" || id == "" {
		return answer{}, badRequest("video needs by: 10 or -10, and the id of what plays")
	}
	return b.inTurn(&b.keys, body, false, func(t turn) answer {
		p, to := b.jumpTo(id, seconds(body, "by"))
		if p == nil {
			return answer{msg: "That video isn't on any more"}
		}
		defer b.forgetStatus()
		how, why := b.give(p, "seek "+strconv.Itoa(to), t)
		if how == noPipe {
			why = silent
		}
		return answer{ok: how == sent, msg: why}
	})
}

// jumpTo is the place that far from where the video is, and the connection to tell: none when another video
// is on. The next press counts from there, as the TV may not have said so by then.
func (b *Rimokon) jumpTo(id string, by int) (p *pipe, to int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p = b.pipe
	if p == nil || p.isOver() || !canJump(p.playing) || word(p.playing, "id") != id {
		return nil, 0
	}
	to = max(0, min(seconds(p.playing, "position")+by, seconds(p.playing, "duration")))
	p.playing = maps.Clone(p.playing) // a page may be getting the other one
	p.playing["position"] = json.Number(strconv.Itoa(to))
	b.pipeUsed = b.clock()
	return p, to
}
