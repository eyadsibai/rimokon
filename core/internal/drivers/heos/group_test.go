//go:build linux || darwin

package heos

import (
	"context"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/sim/heos"
)

// byName has the host names of the tests lead to loopback, without asking for them.
func byName(t *testing.T) {
	t.Helper()
	before := dial
	t.Cleanup(func() { dial = before })
	dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if host, port, err := net.SplitHostPort(addr); err == nil && strings.HasSuffix(host, ".test") {
			addr = net.JoinHostPort("127.0.0.1", port)
		}
		return before(ctx, network, addr)
	}
}

// A speaker that's saved by a host name isn't at that address in the list of players: it's asked which it is.
func TestGroupWithSpeakersSavedByName(t *testing.T) {
	defer func(wait time.Duration) { whoWait = wait }(whoWait)
	whoWait = time.Second
	byName(t)
	sim, err := heos.Start(heos.Options{Host: "127.0.0.1", Port: heos.FreePort, ControlPort: heos.FreePort})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sim.Close() })
	if err := sim.Set(map[string]any{"groups": []any{}}); err != nil {
		t.Fatal(err)
	}
	called := func(name, host, pid string, port int) *Speaker {
		return &Speaker{info: device.Info{Kind: "heos", Name: name, Host: host}, host: host, port: port, pid: pid}
	}
	gone := serve(t, map[string]string{"get_players": "<close>"})
	den, kitchen := called("den", "room.test", "", sim.Port()), called("kitchen", "127.0.0.1", "77", sim.Port())
	off, other := called("off", "room.test", "", gone.port), called("other", "127.0.0.1", "5", sim.Port()) // no such player
	places := func(s *Speaker, want ...device.GroupPlace) {
		t.Helper()
		if g, err := s.Group(t.Context(), []device.Speaker{den, off, other}); err != nil || !reflect.DeepEqual(g.Places, want) || g.More != nil {
			t.Errorf("%+v %v, want %v", g, err, want)
		}
	}
	places(kitchen, device.Apart, device.Elsewhere, device.Elsewhere)
	if err := kitchen.Join(t.Context(), den); err != nil {
		t.Fatal(err)
	}
	if got := sim.State().Groups; !reflect.DeepEqual(got, [][]string{{"-1234", "77"}}) {
		t.Errorf("the groups are %v", got)
	}
	places(kitchen, device.Along, device.Elsewhere, device.Elsewhere)
	for _, c := range []struct {
		to   *Speaker
		want string
	}{{off, "off isn't in the same system as den, or it's off"}, {other, "other isn't in the same system as den, or it's off"},
		{called("living", "127.0.0.1", "", sim.Port()), "den and living are one speaker"}} {
		if err := den.Join(t.Context(), c.to); err == nil || err.Error() != c.want {
			t.Errorf("%v, want %s", err, c.want)
		}
	}
	if got := sim.State().Groups; !reflect.DeepEqual(got, [][]string{{"-1234", "77"}}) {
		t.Errorf("a refusal changed the groups: %v", got)
	}
}

// What a speaker says of its groups, as the document has it and as it might.
func TestWhatItSaysOfItsGroups(t *testing.T) {
	const players = `{"heos": {"command": "player/get_players", "result": "success", "message": ""}, "payload": [` +
		`{"name": "Den", "pid": 1, "ip": "127.0.0.1"}, {"name": "Kitchen", "pid": 2, "ip": "192.0.2.2"}, {"pid": 3, "ip": "192.0.2.3"}]}` + "\r\n"
	groups := func(command, rest string) string {
		return `{"heos": {"command": "` + command + `", "result": "success", "message": ""}` + rest + "}\r\n"
	}
	member := func(pid, role string) string { return `{"name": "x", "pid": ` + pid + `, "role": "` + role + `"}` }
	group := func(members string) string {
		return `, "payload": [{"name": "a + b", "gid": 1, "players": [` + members + `]}]`
	}
	for _, c := range []struct {
		name, answer string
		more         []string
		fails        string
	}{
		{"none", groups("player/get_groups", ""), nil, ""},
		{"an empty list", groups("group/get_groups", `, "payload": []`), nil, ""},
		{"one it's in", groups(" player/ get_groups ", group(member("2", "member")+","+member("1", "leader"))), []string{"Kitchen"}, ""},
		{"a player with no name", groups("group/get_groups", group(member("1", "leader")+","+member("3", "member"))), []string{"3"}, ""},
		{"one it isn't in", groups("group/get_groups", group(member("2", "leader")+","+member("3", "member"))), nil, ""},
		{"one with odd players", groups("group/get_groups", `, "payload": [{"players": [1, {"pid": "x"}, {"pid": 1}]}, 5, {}]`), nil, ""},
		{"no list", groups("group/get_groups", `, "payload": "none"`), nil, "the HEOS speaker answered get_groups with no list of groups"},
	} {
		s := serve(t, map[string]string{"get_players": players, "heos://group/get_groups": c.answer})
		den := &Speaker{info: device.Info{Kind: "heos", Name: "den", Host: "127.0.0.1"}, host: "127.0.0.1", port: s.port}
		g, err := den.Group(t.Context(), nil)
		said := ""
		if err != nil {
			said = err.Error()
		}
		if said != c.fails || !reflect.DeepEqual(g.More, c.more) {
			t.Errorf("%s: %q %q, want %q %q", c.name, g.More, said, c.more, c.fails)
		}
	}
}

// An answer to set_group says who is in the group: without them, or without the one that joined, it isn't done.
func TestWhatItSaysOfAChange(t *testing.T) {
	const players = `{"heos": {"command": "player/get_players", "result": "success", "message": ""}, "payload": [` +
		`{"name": "Den", "pid": 1, "ip": "127.0.0.1"}, {"name": "Kitchen", "pid": 2, "ip": "192.0.2.2"}]}` + "\r\n"
	for message, fails := range map[string]string{
		"gid=2&name=a%26b&pid=2, 1": "", "gid=2&pid=2,1": "", "gid=2&pid=2": "den said yes, and it still isn't with kitchen",
		"gid=2": "the HEOS speaker answered set_group without its players",
	} {
		s := serve(t, map[string]string{"get_players": players, "heos://group/get_groups": `{"heos": {"command": "player/get_groups", "result": "success", "message": ""}}` + "\r\n",
			"heos://group/set_group": `{"heos": {"command": "player/set_group ", "result": "success", "message": "command under process&pid=2,1"}}` + "\r\n" +
				`{"heos": {"command": "player/set_group ", "result": "success", "message": "` + message + `"}}` + "\r\n"})
		called := func(name, pid string) *Speaker {
			return &Speaker{info: device.Info{Kind: "heos", Name: name, Host: "127.0.0.1"}, host: "127.0.0.1", port: s.port, pid: pid}
		}
		said := ""
		if err := called("den", "1").Join(t.Context(), called("kitchen", "2")); err != nil {
			said = err.Error()
		}
		if said != fails {
			t.Errorf("%s: %q, want %q", message, said, fails)
		}
	}
}
