package heos

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/drivers/speaker"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// Groups (section 4.3): get_groups (4.3.1) lists them, and set_group (4.3.3) makes one, changes who is in it, and
// ends it. The first player it names leads the group. There's no way to hand a group on to another leader, so it
// ends when the one that leads it leaves. Any speaker answers for all the players there are.

// They're variables for the tests.
var (
	groupTimeout = 10 * time.Second // for a whole command, as a group takes a while to change
	whoWait      = 2 * time.Second  // for another speaker to say which player it is, when its address doesn't tell
)

// system is what one speaker says of the players, and of their groups.
type system struct {
	c       *conn
	me      string // the pid of the one that's asked
	players []*jsonv.Object
	groups  [][]string // the pids in each group, the leader's first
	names   map[string]string
}

// system asks for the players and their groups on a connection of its own, and hands them to do.
func (s *Speaker) system(ctx context.Context, do func(ctx context.Context, y system) error) error {
	ctx, cancel := context.WithTimeout(ctx, groupTimeout)
	defer cancel()
	c, err := s.connect(ctx)
	if err != nil {
		return err
	}
	defer c.close()
	y := system{c: c, me: s.pid, names: map[string]string{}}
	if y.players, err = s.listPlayers(c); err != nil {
		return err
	}
	if y.me == "" {
		if y.me, err = s.playerOf(c, y.players); err != nil {
			return err
		}
	}
	for _, p := range y.players {
		y.names[pidOf(p)] = nameOf(p)
	}
	_, payload, err := c.command("group/get_groups")
	if err != nil {
		return err
	}
	list, ok := payload.([]any)
	if !ok && payload != nil { // (with no groups there may be no payload)
		return speaker.Fail(device.ErrBadReply, s.host+" answered get_groups with no list of groups", nil)
	}
	for _, v := range list {
		if g := members(jsonv.AsObject(v)); len(g) > 1 {
			y.groups = append(y.groups, g)
		}
	}
	return do(ctx, y)
}

// members are the pids of a group's players, the leader's first.
func members(group *jsonv.Object) (pids []string) {
	list, _ := group.Get("players").([]any)
	for _, v := range list {
		p := jsonv.AsObject(v)
		pid := pidOf(p)
		switch {
		case !pidPattern.MatchString(pid):
		case p.Get("role") == "leader":
			pids = slices.Insert(pids, 0, pid)
		default:
			pids = append(pids, pid)
		}
	}
	return pids
}

// groupOf are the pids of all that play along with pid, its own too: nil when it's on its own.
func (y system) groupOf(pid string) []string {
	i := slices.IndexFunc(y.groups, func(g []string) bool { return slices.Contains(g, pid) })
	if i < 0 {
		return nil
	}
	return y.groups[i]
}

// pid is another speaker's, "" when it isn't one of these players.
func (y system) pid(ctx context.Context, o *Speaker) string {
	pid := o.pid
	if pid == "" {
		for _, p := range y.players {
			if p.Get("ip") == o.host {
				pid = pidOf(p)
			}
		}
	}
	if pid == "" { // it's saved by a name, or off
		ctx, cancel := context.WithTimeout(ctx, whoWait)
		defer cancel()
		if o.player(ctx, func(_ *conn, its string) error { pid = its; return nil }) != nil {
			return ""
		}
	}
	if _, there := y.names[pid]; !there {
		return ""
	}
	return pid
}

func (s *Speaker) Group(ctx context.Context, others []device.Speaker) (g device.SpeakerGroup, err error) {
	g.Places = make([]device.GroupPlace, len(others))
	err = s.system(ctx, func(ctx context.Context, y system) error {
		mine := y.groupOf(y.me)
		pids := make([]string, len(others))
		var asked sync.WaitGroup
		asked.Add(len(others))
		for i, o := range others {
			go func() {
				defer asked.Done()
				pids[i] = y.pid(ctx, o.(*Speaker))
				switch {
				case slices.Contains(mine, pids[i]) || pids[i] == y.me:
					g.Places[i] = device.Along
				case pids[i] != "":
					g.Places[i] = device.Apart
				}
			}()
		}
		asked.Wait()
		for _, pid := range mine {
			if pid != y.me && !slices.Contains(pids, pid) {
				g.More = append(g.More, or(y.names[pid], pid))
			}
		}
		return nil
	})
	return g, err
}

func (s *Speaker) Join(ctx context.Context, other device.Speaker) error {
	return s.system(ctx, func(ctx context.Context, y system) error {
		it := y.pid(ctx, other.(*Speaker))
		switch {
		case it == "":
			return device.NotInOneSystem(s, other)
		case it == y.me:
			return device.OneSpeaker(s, other)
		}
		to := y.groupOf(it)
		if slices.Contains(to, y.me) {
			return nil
		}
		if mine := y.groupOf(y.me); mine != nil {
			if err := s.leave(y.c, mine, y.me); err != nil {
				return err
			}
		}
		if to == nil {
			to = []string{it}
		}
		now, err := setGroup(y.c, append(slices.Clone(to), y.me))
		if err == nil && !slices.Contains(now, y.me) {
			err = device.NotJoined(s, other)
		}
		return err
	})
}

func (s *Speaker) Leave(ctx context.Context) error {
	return s.system(ctx, func(_ context.Context, y system) error {
		mine := y.groupOf(y.me)
		if mine == nil {
			return nil
		}
		return s.leave(y.c, mine, y.me)
	})
}

func (s *Speaker) leave(c *conn, group []string, pid string) error {
	rest := slices.DeleteFunc(slices.Clone(group), func(p string) bool { return p == pid })
	if pid == group[0] || len(rest) == 1 {
		rest = group[:1] // the leader alone: the group ends
	}
	now, err := setGroup(c, rest)
	if err == nil && len(now) > 1 && slices.Contains(now, pid) {
		err = device.NotLeft(s)
	}
	return err
}

// setGroup has these players be a group, and says who is in it then.
func setGroup(c *conn, pids []string) (now []string, err error) {
	fields, _, err := c.command("group/set_group", "pid", strings.Join(pids, ","))
	if err != nil {
		return nil, err
	}
	if fields["pid"] == "" {
		return nil, speaker.Fail(device.ErrBadReply, fmt.Sprintf("%s answered set_group without its players", c.host), nil)
	}
	for _, p := range strings.Split(fields["pid"], ",") {
		now = append(now, textfmt.Strip(p))
	}
	return now, nil
}

func pidOf(player *jsonv.Object) string { return jsonv.Str(player.Get("pid")) }

// nameOf is a player's own name, "" when it has none.
func nameOf(player *jsonv.Object) string {
	if v := player.Get("name"); jsonv.Truthy(v) {
		return textfmt.Printable(jsonv.Str(v))
	}
	return ""
}

func or(s, otherwise string) string {
	if s == "" {
		return otherwise
	}
	return s
}
