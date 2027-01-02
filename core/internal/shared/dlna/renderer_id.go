package dlna

import (
	"context"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/shared/demomode"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// rendererSays is who a renderer's description says it is, and where that was.
type rendererSays struct {
	id   string
	hint rendererHint
	said bool
}

// RendererID asks the renderer at host for its id (UDN), which tells one TV from another, before anything goes to
// it; said is false when nothing there gives one. description is where its answer to a search has that. With "",
// it's read where it was the last time, and searched for at that address at the same time, as for a cast.
func RendererID(ctx context.Context, host, description string) (id string, said bool) {
	port, err := Port()
	if err != nil || demomode.Active() != nil {
		return "", false
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	addrs := hostAddresses(ctx, host)
	if description != "" {
		r := whoIsAt(ctx, host, tvURL(description, addrs), addrs)
		return r.id, r.said
	}
	path := hintPath(host)
	old := loadRendererHint(path, addrs)
	before, now := make(chan rendererSays, 1), make(chan rendererSays, 1)
	go func() { before <- whoIsAt(ctx, host, old.Location, addrs) }()
	go func() {
		loc, _ := searchDescription(ctx, host, AVT, port, addrs)
		if loc == old.Location { // it's being read
			loc = ""
		}
		now <- whoIsAt(ctx, host, loc, addrs)
	}()
	for range 2 {
		select {
		case r := <-before:
			if r.said {
				return r.id, true
			}
		case r := <-now:
			if r.said {
				if r.hint != old {
					r.hint.save(path, addrs)
				}
				return r.id, true
			}
		}
	}
	return "", false
}

// whoIsAt reads the description at loc, "" for none.
func whoIsAt(ctx context.Context, host, loc string, addrs map[string]bool) rendererSays {
	if loc == "" {
		return rendererSays{}
	}
	ctrl, data, err := readService(ctx, host, AVT, loc, addrs)
	if err != nil {
		return rendererSays{}
	}
	return rendererSays{udnOf(textfmt.DecodeIgnore(data)), rendererHint{Location: loc, Identity: rendererID(data, loc, ctrl)}, true}
}

// udnOf is the UDN of the device with the player in a description: the last one before it, as a device gives its
// own before its services and the devices in it. Each has one by the standard. One without is still told from those
// that have one.
func udnOf(xml string) string {
	before, _, _ := strings.Cut(xml, AVT)
	for _, part := range []string{before, xml} {
		if all := between(part, "<UDN>", "</UDN>", false, true); len(all) > 0 {
			return textfmt.Strip(all[len(all)-1])
		}
	}
	return "none"
}
