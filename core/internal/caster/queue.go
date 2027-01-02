package caster

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// ---------- the queue's file ----------

func (p *queuePlayer) loadQueue() {
	if p.queueFile != "" {
		if _, err := os.Stat(p.moveFile()); err == nil {
			p.interrupted = true
			p.message = "A move was interrupted. Check both TVs before resuming playback."
		}
	}
	data, err := os.ReadFile(p.queueFile)
	if err != nil {
		return
	}
	v, err := jsonv.LoadText(data)
	if err != nil {
		return
	}
	o := jsonv.AsObject(v)
	list, _ := o.Get("items").([]any)
	for _, x := range list {
		i := jsonv.AsObject(x)
		src := text(i.Get("src"))
		if src == "" {
			continue
		}
		it := item{Src: src, Kind: text(i.Get("kind")), Title: text(i.Get("title")), credits: credits{text(i.Get("artist")), text(i.Get("album"))}, Server: text(i.Get("server")),
			Transcode: jsonv.Truthy(i.Get("transcode")), Audio: i.Get("audio") == true, Subs: !i.Has("subs") || jsonv.Truthy(i.Get("subs")), Duration: int(number(i.Get("duration"))),
			fromStart: i.Get("from_start") == true, startAt: max(int(number(i.Get("start_at"))), 0)}
		if delay := number(i.Get("subtitle_offset_ms")); delay >= -float64(maxSubtitleOffset) && delay <= float64(maxSubtitleOffset) {
			it.delay = subtitleOffset(delay)
		}
		if it.Kind != "url" && it.Kind != "library" && it.Kind != computerSound {
			it.Kind = "file"
		}
		p.items = append(p.items, it)
	}
	if o.Has("index") {
		p.index = max(-1, min(int(number(o.Get("index"))), len(p.items)-1))
	}
	if s := speakersOf(o.Get("speakers")); s != nil {
		p.tv.on(s.agreed(text(o.Get("yes"))))
	}
	if o.Get("waits") == true && p.current() != nil { // it waits on (#829): one from before v0.14.0 doesn't say so
		p.state, p.asked.waits = "paused", true
		if p.tv.speakers != nil {
			return
		}
		on := jsonv.AsObject(o.Get("tv"))
		p.tv.name, p.tv.host = text(on.Get("name")), text(on.Get("host"))
		if text(on.Get("via")) == "chromecast" {
			p.tv.via = "chromecast"
		}
	}
}

// savedQueue is the state that a new service would start with, at the queue that the last one kept: idle,
// or paused if that waits. nil when it's empty, or there is none.
func savedQueue(stateDir string) *jsonv.Object {
	p := &queuePlayer{queueFile: queueIn(stateDir), state: "idle", index: -1, tv: tv{via: "dlna"}}
	if p.loadQueue(); len(p.items) == 0 {
		return nil
	}
	return p.Status().State
}

// queueIn is the file that keeps the queue.
func queueIn(stateDir string) string { return filepath.Join(stateDir, "queue.json") }

func (p *queuePlayer) saveQueue() {
	items := []any{}
	for _, i := range p.items {
		o := jsonv.NewObject().Set("src", i.Src).Set("kind", i.Kind).Set("title", i.Title).Set("transcode", i.Transcode).
			Set("subs", i.Subs).Set("duration", i.Duration)
		i.tell(o)
		if i.Audio {
			o.Set("audio", true)
		}
		if i.fromStart {
			o.Set("from_start", true)
			if i.startAt > 0 {
				o.Set("start_at", i.startAt)
			}
		}
		if i.delay != 0 {
			o.Set("subtitle_offset_ms", jsonv.Number(strconv.FormatInt(int64(i.delay), 10)))
		}
		if i.Server != "" {
			o.Set("server", i.Server)
		}
		items = append(items, o)
	}
	o := jsonv.NewObject().Set("items", items).Set("index", p.index)
	s := p.tv.wants()
	if s != nil { // it's for them, whenever it goes on
		o.Set("speakers", s.object()).Set("yes", s.key())
	}
	if p.asked.waits && s != nil {
		o.Set("waits", true)
	} else if p.asked.waits { // a service from before v0.14.0 leaves these two alone, and drops them as it writes
		on := jsonv.NewObject().Set("name", p.tv.name).Set("via", p.tv.via)
		if p.tv.host != "" && !p.finder.known(p.tv.name) { // the settings have the others' addresses
			on.Set("host", p.tv.host)
		}
		o.Set("waits", true).Set("tv", on)
	}
	err := config.WritePrivate(p.queueFile, []byte(jsonv.Dumps(o, true)))
	p.saves.behind = err != nil
	p.kept(err)
}

// catchUp writes the queue again if that failed the last time. Until it's written, only this service has it.
func (p *queuePlayer) catchUp() {
	if p.saves.behind {
		p.saveQueue()
	}
}

// kept logs, once, that the queue or a position couldn't be written: the video goes on.
func (p *queuePlayer) kept(err error) {
	if err != nil && !p.saves.failed {
		p.log("WARN", "can't keep the queue and where videos were stopped: "+err.Error())
	}
	p.saves.failed = err != nil
}

// ---------- changing it ----------

// numbered is a video's place in the queue, from a number counted from 1; ok is false when
// there's no such place.
func (p *queuePlayer) numbered(args []any, n int) (at int, ok bool, err error) {
	s, err := argument(args, n)
	if err != nil {
		return 0, false, err
	}
	at, err = itemNumber(s)
	return at - 1, err == nil && at >= 1 && at <= len(p.items), err
}

// noNext is why there's nothing in the queue to go on to, nil if there is.
func (p *queuePlayer) noNext() error {
	switch {
	case len(p.items) == 0:
		return refusal("nothing is playing")
	case p.index+1 >= len(p.items):
		return refusal("there's nothing after this one in the queue")
	}
	return nil
}

// itemNumber reads a video's number, as cast status counts them: 0 for one too large for any queue.
func itemNumber(s string) (int, error) {
	at, err := strconv.Atoi(textfmt.Strip(s))
	if errors.Is(err, strconv.ErrRange) {
		return 0, nil
	} else if err != nil {
		return 0, refusal("can't read " + textfmt.Repr(s) + " as a video's number; rimokon cast status lists them")
	}
	return at, nil
}

// seekTo reads where a seek goes: a place in seconds, or so many seconds on or back from here.
func seekTo(where string) (to float64, relative bool, err error) {
	if relativeRe.MatchString(where) {
		by, _ := strconv.Atoi(where)
		return float64(by), true, nil
	}
	t, ok := dlna.Seconds(where)
	if !ok {
		return 0, false, refusal("can't read " + textfmt.Repr(where) + " as a time")
	}
	return float64(t), false, nil
}

func (p *queuePlayer) add(instead bool, args []any, opts *jsonv.Object) error {
	var items []item
	for i := range args {
		src, err := argument(args, i)
		if err != nil {
			return err
		}
		items = append(items, p.newItem(src, opts))
	}
	if len(items) == 0 {
		return refusal("there's nothing to play")
	}
	if !instead && len(p.items) > 0 {
		items[0].startsAt(opts)
		first := len(p.items)
		p.items = append(p.items, items...)
		if resting(p.state) {
			p.start(first, false, opts)
		}
		p.saveQueue()
		return nil
	}
	start := int(number(opts.Get("start")))
	if start < 0 || start >= len(items) {
		return refusal(fmt.Sprintf("there's no video %d to start with", start+1))
	}
	items[start].startsAt(opts)
	if instead {
		p.savePosition()
	}
	p.items, p.index = items, -1
	p.asked.waits, p.tv.wasOn = false, false // that was the queue before
	p.start(start, false, opts)
	return nil
}

func (p *queuePlayer) newItem(src string, opts *jsonv.Object) item {
	it := item{Src: src, Kind: "file", Title: src[strings.LastIndexByte(src, '/')+1:],
		Transcode: jsonv.Truthy(opts.Get("transcode")), Audio: jsonv.Truthy(opts.Get("audio")), Subs: !jsonv.Truthy(opts.Get("no_subs")),
		fromStart: jsonv.Truthy(opts.Get("from_start"))}
	switch {
	case isLibrary(src):
		it.Kind, it.Title = "library", src
		if t := text(jsonv.AsObject(opts.Get("titles")).Get(src)); t != "" {
			it.Title = t
		}
		if p.library != nil {
			it.Server, _ = p.library.Server(src) // which one: "" isn't checked later
		}
	case IsURL(src):
		it.Kind, it.Title = "url", LinkTitle(src)
	case it.Audio && src == computerSound:
		it.Kind, it.Title = computerSound, computerSoundTitle
	}
	return it
}

// startsAt takes the place that a command asks for, whatever is remembered: cast play --at.
func (it *item) startsAt(opts *jsonv.Object) {
	if opts.Has("at") {
		it.fromStart, it.startAt = true, max(int(number(opts.Get("at"))), 0)
	}
}

func (p *queuePlayer) remove(n int) {
	current, was := n == p.index, active(p.state)
	if current {
		p.savePosition()
		p.halt()
	}
	p.items = slices.Delete(p.items, n, n+1)
	switch {
	case n < p.index:
		p.index--
	case current && p.asked.waits && n < len(p.items):
		p.wait(n)
	case current && was && n < len(p.items):
		p.start(n, false, nil)
	case current:
		p.index = min(n, len(p.items)-1)
		p.forget()
		p.set("idle", "")
	}
	p.saveQueue()
}

func (p *queuePlayer) move(from, to int) {
	it := p.items[from]
	p.items = slices.Insert(slices.Delete(p.items, from, from+1), to, it)
	switch { // the one that plays goes on being it
	case p.index == from:
		p.index = to
	case from < p.index && to >= p.index:
		p.index--
	case from > p.index && to <= p.index && p.index >= 0:
		p.index++
	}
	p.saveQueue()
}

// ---------- going on to the next ----------

// finished is a video seen to its end: on to the next.
func (p *queuePlayer) finished() {
	p.keep(p.current(), p.on.length, true)
	switch {
	case p.index+1 >= len(p.items):
		p.takeBack()
		p.set("idle", "Finished")
	case p.asked.owes, p.asked.paused:
		// Paused before it was seen to play (#721), or as it ended (#787): whoever asked expects no more
		// to play. A TV's own word that it's paused isn't enough, as some may say so at each video's end.
		p.wait(p.index + 1)
	default:
		p.letGo()
		p.goTo(p.index+1, false, true, nil)
	}
}

// wait stops the queue at a video that hasn't been got ready, paused, until it's played.
func (p *queuePlayer) wait(n int) {
	p.takeBack()
	p.forget()
	p.index = n
	p.set("paused", "")
	p.asked.waits = true
	p.saveQueue()
}
