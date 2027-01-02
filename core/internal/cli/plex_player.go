package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/exitcode"
	"github.com/eyadsibai/rimokon/core/internal/shared/library"
	"github.com/eyadsibai/rimokon/core/internal/shared/netdial"
	"github.com/eyadsibai/rimokon/core/internal/shared/plex"
	"github.com/eyadsibai/rimokon/core/internal/shared/term"
)

// The Plex app on a TV as a player that can be asked and told (shared/plex/player.go): rimokon plex bind, unbind and titles,
// and its remote control for a move and for status. Which app is on which TV is for the person to say: a name or an address
// alone proves nothing, and what's started or paused would be on somebody else's TV.

func (a movedApp) plex() bool { return a.known != nil && a.known.Label == "Plex" }

// saved is the TV as the settings have it: with the address that its driver has found it at since the command began.
func (c *command) saved() *config.Dict {
	_, tvs := config.TVs(c.settings)
	before := tvs[c.tv]
	if s, err := config.Settings(); err == nil && before != nil {
		_, tvs = config.TVs(s)
		if now := tvs[c.tv]; now != nil && now.Value("kind") == c.kind && config.SameTV(before, now) {
			return now
		}
	}
	return before
}

// plexWay is how a player is reached: at the TV itself, or through the server that it's known from.
func plexWay(p plex.Player, host string, libs []library.Library) (plex.Way, error) {
	if p.Server == "" {
		return plex.At(net.JoinHostPort(host, strconv.Itoa(p.Port))), nil
	}
	for _, l := range libs {
		if l.Kind == "plex" && l.Server == p.Server {
			s, err := l.Open()
			if err != nil {
				return nil, err
			}
			return s.Passes(), nil
		}
	}
	return nil, errors.New("the Plex server that passes on what its Plex app is told isn't set up here any more; see: rimokon plex servers")
}

// plexRemote is the remote control of the Plex app that was tied to a TV, once it has said that it's still that one: nil
// when none was. look has it looked for at the TV's other ports too, where it may listen since it was opened again.
func (b *rimokon) plexRemote(ctx context.Context, a *plex.Account, tv *config.Dict, look bool) (*plex.Remote, error) {
	name, host := tv.Value("name"), tv.Value("host")
	p, err := plex.Bound(name)
	if p == nil || err != nil {
		return nil, err
	}
	if p.Account != a.Whose() {
		return nil, errors.New("its Plex app was tied to it with another Plex account; tie it again: rimokon plex bind " + name)
	}
	r, err := b.plexAsk(ctx, a, *p, host)
	if err == nil || !look || p.Server != "" || ctx.Err() != nil {
		return r, err
	}
	if now, e := plex.Look(ctx, host); e == nil && now != nil && now.ID == p.ID && now.Port != p.Port {
		p.Port = now.Port
		if r, err = b.plexAsk(ctx, a, *p, host); err == nil {
			plexListens(ctx, name, *p)
		}
	}
	return r, err
}

// plexListens keeps the port of a TV's Plex app for the next time, unless another command untied it or is at that now.
func plexListens(ctx context.Context, tv string, p plex.Player) {
	ctx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	unlock, err := plex.Lock(ctx)
	if err != nil {
		return
	}
	defer unlock()
	if now, err := plex.Bound(tv); err == nil && now != nil && now.ID == p.ID {
		now.Port = p.Port
		now.Bind(tv) // (an error means that it's looked for again)
	}
}

// plexAsk is a player's remote control, once the player has answered.
func (b *rimokon) plexAsk(ctx context.Context, a *plex.Account, p plex.Player, host string) (*plex.Remote, error) {
	way, err := plexWay(p, host, library.AllFrom(b.settings))
	if err != nil {
		return nil, err
	}
	r := a.Control(p, way)
	r.Player, err = r.Check(ctx)
	if err != nil {
		return nil, err
	}
	return r, nil
}

// plexPlayers are the Plex apps that may be the one on a TV, each of which has answered. why is what was wrong with another.
func (b *rimokon) plexPlayers(ctx context.Context, a *plex.Account, tv *config.Dict) (found []*plex.Remote, why error) {
	host := tv.Value("host")
	at, err := netdial.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, cmp.Or(ctx.Err(), fmt.Errorf("the address of %s isn't found", tv.Value("name")))
	}
	try := func(p plex.Player) {
		if slices.ContainsFunc(found, func(r *plex.Remote) bool { return r.Player.ID == p.ID }) || ctx.Err() != nil {
			return
		}
		r, err := b.plexAsk(ctx, a, p, host)
		if err == nil && !r.Player.Does("timeline") {
			err = errors.New("its Plex app doesn't say what it plays")
		}
		if err != nil {
			why = err
			return
		}
		found = append(found, r)
	}
	if p, err := plex.Look(ctx, host); err == nil && p != nil {
		try(*p)
	}
	listed, err := a.Players(ctx, at)
	if plex.SignedOut(err) {
		return nil, err
	}
	for _, p := range listed {
		try(p)
	}
	for _, l := range library.AllFrom(b.settings) {
		if l.Kind != "plex" {
			continue
		}
		s, err := l.Open()
		if err != nil {
			continue
		}
		seen, _, _ := s.Passes().Players(ctx) // (none from a server that doesn't tell)
		for _, p := range seen {
			if plex.IsAt(p.Host, at) {
				try(p)
			}
		}
	}
	return found, cmp.Or(ctx.Err(), why)
}

// plexTV is the TV that a command of the Plex app means, and the words after it: no more than most.
func (b *rimokon) plexTV(args []string, most int, usage string) (*config.Dict, []string, error) {
	option := slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "-") })
	want := b.wantTV
	if !b.explicitTVSet && len(args) > 0 {
		want, args = args[0], args[1:]
	}
	if option || len(args) > most {
		return nil, nil, exitcode.Wrong("%s", usage)
	}
	tv, err := config.ResolveTV(want, b.settings)
	if err == nil && tv == nil {
		err = errNoTV
	}
	return tv, args, err
}

func (b *rimokon) plexBind(ctx context.Context, args []string) error {
	tv, args, err := b.plexTV(args, 1, "usage: rimokon plex bind [TV] [NAME|ID]")
	if err != nil {
		return err
	}
	name := tv.Value("name")
	a, err := plex.Load()
	if err != nil {
		return err
	}
	found, why := b.plexPlayers(ctx, a, tv)
	if ctx.Err() != nil {
		return errCancelled
	}
	if len(found) == 0 {
		if plex.SignedOut(why) {
			return why
		}
		said := "no Plex app answers on " + name
		if why != nil {
			said += " (" + why.Error() + ")"
		}
		return errors.New(said + ". Open Plex there, sign in to it, and let others control it, if its settings have that; then try again")
	}
	for _, r := range found {
		fmt.Fprintf(b.stdout, "Plex on %s: %s\n", name, b.plexDoes(ctx, r))
	}
	if ctx.Err() != nil {
		return errCancelled
	}
	r, err := b.plexPick(ctx, found, name, strings.Join(args, ""))
	if err != nil {
		return err
	}
	for _, other := range otherTVs(b.settings, name) {
		if p, _ := plex.Bound(other); p != nil && p.ID == r.Player.ID {
			return fmt.Errorf("that Plex app is tied to %s; if it's on %s now, first: rimokon plex unbind %s", other, name, other)
		}
	}
	return b.plexTie(ctx, a, r.Player, name)
}

func otherTVs(s *config.Dict, name string) []string {
	names, _ := config.TVs(s)
	return slices.DeleteFunc(slices.Clone(names), func(n string) bool { return n == name })
}

// plexDoes is a player and what it's doing, for somebody to compare with the TV.
func (b *rimokon) plexDoes(ctx context.Context, r *plex.Remote) string {
	what := "it doesn't say what it does"
	if now, err := r.Now(ctx); err == nil {
		switch what = "it plays "; {
		case now.Idle():
			what = "nothing plays"
		case now.Key == "":
			what += "something"
		default:
			film := "a film"
			if row, _, err := b.plexFilm(ctx, now); err == nil {
				film = row.Label()
			}
			what += film + ", at " + clock(int(now.At.Seconds()))
		}
		if now.State == "paused" {
			what += ", paused"
		}
	}
	return fmt.Sprintf("%s (%s, %s); %s", cmp.Or(r.Player.Name, "no name"), cmp.Or(r.Player.Product, "Plex"), r.Player.ID, what)
}

// plexPick is the one that the person means: named on the command line, or confirmed.
func (b *rimokon) plexPick(ctx context.Context, found []*plex.Remote, tv, named string) (*plex.Remote, error) {
	if named != "" {
		is := slices.DeleteFunc(slices.Clone(found), func(r *plex.Remote) bool {
			return r.Player.ID != named && !strings.EqualFold(r.Player.Name, named)
		})
		if len(is) == 1 {
			return is[0], nil
		}
		return nil, exitcode.Wrong("none of them is that one; say its ID, which is in the brackets: rimokon plex bind %s ID", tv)
	}
	if _, err := term.Get(os.Stdin.Fd()); err != nil {
		if len(found) == 1 {
			return nil, exitcode.Wrong("if that's the one on %s: rimokon plex bind %s %s", tv, tv, found[0].Player.ID)
		}
		return nil, exitcode.Wrong("say which one is on %s, by its ID, which is in the brackets: rimokon plex bind %s ID", tv, tv)
	}
	if len(found) == 1 {
		said, err := b.answer(ctx, "Is that the Plex app on "+tv+"? [Y/n] ", false)
		if err != nil {
			return nil, errCancelled
		}
		if said = strings.ToLower(strings.TrimSpace(said)); said != "" && said != "y" && said != "yes" {
			return nil, errors.New("nothing was tied to " + tv)
		}
		return found[0], nil
	}
	said, err := b.answer(ctx, fmt.Sprintf("Which one is on %s, 1 to %d? ", tv, len(found)), false)
	if err != nil {
		return nil, errCancelled
	}
	n, err := strconv.Atoi(strings.TrimSpace(said))
	if err != nil || n < 1 || n > len(found) {
		return nil, errors.New("nothing was tied to " + tv)
	}
	return found[n-1], nil
}

// plexTie saves which one is on a TV, unless the sign-in ended meanwhile.
func (b *rimokon) plexTie(ctx context.Context, a *plex.Account, p plex.Player, tv string) error {
	unlock, err := plex.Lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	if err := plexStill(a); err != nil {
		return err
	}
	if before, _ := plex.Bound(tv); before != nil && before.ID == p.ID {
		p.Titles = before.Titles
	}
	p.Account = a.Whose()
	if err := p.Bind(tv); err != nil {
		return err
	}
	fmt.Fprintf(b.stdout, "Tied it to %s. rimokon move now takes along what it plays, at the same second.\n", tv)
	if !p.Does("playback") {
		fmt.Fprintln(b.stdout, "It can't be told to play something, so a film can go from it to another TV, and not to it.")
	}
	if !p.Titles {
		fmt.Fprintf(b.stdout, "To have the title and the place in rimokon status, the bar and the phone page: rimokon plex titles %s on\n", tv)
	}
	return nil
}

func (b *rimokon) plexUnbind(ctx context.Context, args []string) error {
	tv, _, err := b.plexTV(args, 0, "usage: rimokon plex unbind [TV]")
	if err != nil {
		return err
	}
	unlock, err := plex.Lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	was, err := plex.Unbind(tv.Value("name"))
	if err != nil {
		return err
	}
	if !was {
		fmt.Fprintf(b.stdout, "No Plex app is tied to %s.\n", tv.Value("name"))
		return nil
	}
	fmt.Fprintf(b.stdout, "Rimokon leaves the Plex app on %s alone now.\n", tv.Value("name"))
	return nil
}

// plexTitles says whether status may ask the Plex app on a TV what it plays, or changes that.
func (b *rimokon) plexTitles(ctx context.Context, args []string) error {
	to := ""
	if n := len(args); n > 0 && (args[n-1] == "on" || args[n-1] == "off") {
		to, args = args[n-1], args[:n-1]
	}
	tv, _, err := b.plexTV(args, 0, "usage: rimokon plex titles [TV] [on|off]")
	if err != nil {
		return err
	}
	name := tv.Value("name")
	if to != "" {
		unlock, err := plex.Lock(ctx)
		if err != nil {
			return err
		}
		defer unlock()
	}
	p, err := plex.Bound(name)
	if err != nil {
		return err
	}
	if p == nil {
		if to == "on" {
			return fmt.Errorf("Rimokon doesn't know the Plex app on %s yet; first: rimokon plex bind %s", name, name)
		}
		fmt.Fprintf(b.stdout, "off: no Plex app is tied to %s\n", name)
		return nil
	}
	if to != "" && p.Titles != (to == "on") {
		p.Titles = to == "on"
		if err := p.Bind(name); err != nil {
			return err
		}
	}
	if !p.Titles {
		fmt.Fprintf(b.stdout, "off: what Plex plays on %s isn't shown\n", name)
		return nil
	}
	fmt.Fprintf(b.stdout, "on: rimokon status, the bar and the phone page show what Plex plays on %s, and where it is\n", name)
	return nil
}

// plexTells is how long status waits for the Plex app on a TV and the film's server.
const plexTells = 1500 * time.Millisecond

// plexShows is what Plex plays on the TV, for status: nil where nobody switched that on (rimokon plex titles), while another app is
// on its screen, and when the app doesn't say. Status is asked all the time, by the bar and the phone page too: so only the app and
// the film's own server are asked here, and not for long. On a TV that can't say what's on its screen, Plex is mostly closed when
// the app doesn't answer, so it isn't looked for.
func (c *command) plexShows(ctx context.Context, app string) *device.Playing {
	says := device.About(c.kind).SaysApp
	if c.tv == "" || says && !appOf(c.kind, app, "").plex() || config.OtherAddress(c.kind) != "" {
		return nil
	}
	if p, err := plex.Bound(c.tv); err != nil || p == nil || !p.Titles {
		return nil
	}
	tv := c.saved()
	a, err := plex.Load()
	if err != nil || tv == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(library.Quietly(ctx), plexTells)
	defer cancel()
	r, err := c.plexRemote(ctx, a, tv, says)
	if err != nil || r == nil {
		return nil
	}
	now, err := r.Now(ctx)
	if err != nil || now.Idle() || now.Key == "" {
		return nil
	}
	playing := &device.Playing{App: "Plex", State: now.State, Position: now.At, Duration: now.Length}
	if row, _, err := c.plexFilm(ctx, now); err == nil {
		playing.Title = row.Label()
	}
	return playing
}

// plexServer is the library whose server has an id.
func (b *rimokon) plexServer(id string) (*library.Server, error) {
	for _, l := range library.AllFrom(b.settings) {
		if l.Kind == "plex" && l.Server != "" && l.Server == id {
			return l.Open()
		}
	}
	return nil, errors.New("the film's Plex server isn't set up here; see: rimokon plex servers")
}

// plexFilm is what a player says that it plays, as its server has it. one is whether it's in one file, so that a place in it is
// the same everywhere.
func (b *rimokon) plexFilm(ctx context.Context, now plex.Now) (row library.Row, one bool, err error) {
	s, err := b.plexServer(now.Server)
	if err != nil {
		return row, false, err
	}
	return s.Film(ctx, now.Key)
}
