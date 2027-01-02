//go:build linux || darwin

package heos

import (
	"errors"
	"slices"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

var errGroups = errors.New(`groups: null or [["<pid>", "<pid>", ...], ...], the leader's first and each player in one`)

// groupsOf reads Set's groups of these players.
func groupsOf(v any, pids []string) ([][]string, error) {
	list, ok := v.([]any)
	if v != nil && !ok {
		return nil, errGroups
	}
	var groups [][]string
	var seen []string
	for _, g := range list {
		members, _ := g.([]any)
		var group []string
		for _, m := range members {
			id := jsonv.Str(m)
			if !slices.Contains(pids, id) || slices.Contains(seen, id) {
				return nil, errGroups
			}
			group, seen = append(group, id), append(seen, id)
		}
		if len(group) < 2 {
			return nil, errGroups
		}
		groups = append(groups, group)
	}
	return groups, nil
}

// groupOf is the place in groups of the one that a player is in, and its place there (-1: none) (s.mu held).
func (s *Sim) groupOf(id string) (group, place int) {
	for i, g := range s.groups {
		if j := slices.Index(g, id); j >= 0 {
			return i, j
		}
	}
	return -1, -1
}

// player is the one with this pid, nil when there's none (s.mu held).
func (s *Sim) player(id string) *jsonv.Object {
	for _, p := range s.players {
		if pid(p) == id {
			return p
		}
	}
	return nil
}

// grouped is a group command's answer (s.mu held). In the document's own examples it's called player/…,
// so it is here too, but for "terse".
func (s *Sim) grouped(name string, q map[string]string, pad string) string {
	if s.mode != "terse" {
		pad = strings.Replace(pad, "group", "player", 1)
	}
	if name == "group/get_groups" {
		list := []any{}
		for _, g := range s.groups {
			players, names := []any{}, []string{}
			for i, id := range g {
				role := "member"
				if i == 0 {
					role = "leader"
				}
				p := s.player(id)
				players = append(players, simkit.Dict("name", p.Get("name"), "pid", s.sent(p), "role", role))
				names = append(names, jsonv.Str(p.Get("name")))
			}
			list = append(list, simkit.Dict("name", strings.Join(names, " + "), "gid", s.sent(s.player(g[0])), "players", players))
		}
		return reply("", list, "success", pad)
	}
	if name != "group/set_group" {
		return reply("eid=1&text=Unrecognized Command", nil, "fail", pad)
	}
	refuse := func(why string) string { return reply(why+"&pid="+q["pid"], nil, "fail", pad) }
	ids := strings.Split(q["pid"], ",")
	for i, id := range ids {
		if s.player(id) == nil || slices.Contains(ids[:i], id) {
			return refuse("eid=2&text=ID Not Valid")
		}
	}
	at, place := s.groupOf(ids[0])
	if place > 0 || len(ids) == 1 && at < 0 { // it leads none
		return refuse("eid=7&text=Command Could Not Be Executed")
	}
	for _, id := range ids[1:] {
		if i, _ := s.groupOf(id); i >= 0 && i != at { // taken from another one
			return refuse("eid=7&text=Command Could Not Be Executed")
		}
	}
	if len(ids) == 1 {
		if !s.groupStuck {
			s.groups = slices.Delete(s.groups, at, at+1)
		}
		return reply("pid="+ids[0], nil, "success", pad)
	}
	if s.groupStuck {
		ids = ids[:len(ids)-1]
	} else if at < 0 {
		s.groups = append(s.groups, ids)
	} else {
		s.groups[at] = ids
	}
	var names []string
	for _, id := range ids {
		names = append(names, jsonv.Str(s.player(id).Get("name")))
	}
	return reply("gid="+ids[0]+"&name="+quote(strings.Join(names, " + "))+"&pid="+strings.Join(ids, ","), nil, "success", pad)
}

// sent is a player's pid as get_players sends it.
func (s *Sim) sent(p *jsonv.Object) any {
	if s.stringPIDs {
		return pid(p)
	}
	return p.Get("pid")
}
