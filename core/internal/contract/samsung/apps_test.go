//go:build linux || darwin

package samsung

// Apps and links.

import (
	"cmp"
	"net"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/samsung"
)

// How the TV can be about its list of apps.
var (
	unlisted  = to{"list_apps": false}   // it doesn't answer (many 2020+ models)
	listError = to{"list_apps": "error"} // it says no
)

// allJSON is a list of apps as rimokon apps --all --json prints it.
func allJSON(list []app) string {
	var items []string
	for _, a := range list {
		items = append(items, "  {\n    \"id\": \""+a.id+"\",\n    \"title\": \""+a.name+"\"\n  }")
	}
	return "[\n" + strings.Join(items, ",\n") + "\n]\n"
}

func TestApps_AppsListed(t *testing.T) {
	t.Parallel()
	// A real TV sends ed.edenTV.update after connecting, before the list, and may send other
	// frames, not all JSON: they're skipped
	for what, changes := range map[string]to{"as usual": {}, "no update first": {"eden_update": false}, "other frames": {"noise": true}} {
		t.Run(what, func(t *testing.T) {
			h := newTV(t)
			h.sim.Set(changes)
			h.Rimokon("app").Want(0, table(listed), "")
			h.Rimokon("apps", "--all").Want(0, table(listed), "")
			h.Rimokon("apps", "--all", "--json").Want(0, allJSON(listed), "")
		})
	}
}

func TestApps_AppsNotListed(t *testing.T) {
	t.Parallel()
	// The IDs Rimokon knows, which apps --all refuses
	for what, changes := range map[string]to{"no answer": unlisted, "an error": listError} {
		t.Run(what, func(t *testing.T) {
			h := newTV(t)
			h.sim.Set(changes)
			soon := func(args ...string) func() {
				began := time.Now()
				return func() {
					if took := time.Since(began); took > 8*time.Second { // it once waited 10 s for the list
						t.Errorf("rimokon %s took %v", name(args), took)
					}
				}
			}
			check := soon("app")
			h.Rimokon("app").Want(0, table(known), "")
			check()
			for _, args := range [][]string{{"apps", "--all"}, {"apps", "--all", "--json"}} {
				check := soon(args...)
				h.Rimokon(args...).Want(2, "", cant("list its apps"))
				check()
			}
		})
	}
}

func (h *home) wantProbes(ids ...string) {
	h.t.Helper()
	if got := h.state().AppProbes; !slices.Equal(got, ids) {
		h.t.Errorf("the TV was asked whether it has %q, want %q", got, ids)
	}
}

func (h *home) wantListAsks(n int) {
	h.t.Helper()
	if got := h.state().AppListAsks; got != n {
		h.t.Errorf("the TV was asked for its apps %d times, want %d", got, n)
	}
}

func TestApps_AKnownAppIsAskedForByItsIDs(t *testing.T) {
	t.Parallel()
	// No app list is asked for, so a TV that won't list its apps doesn't slow it
	for what, changes := range map[string]to{"listed": {}, "not listed": unlisted} {
		t.Run(what, func(t *testing.T) {
			h := newTV(t)
			h.sim.Set(changes)
			h.Rimokon("app", "netflix").Want(0, "launched Netflix\n", "")
			h.wantProbes("3201907018807")
			h.wantListAsks(0)
			h.wantLaunches(overREST("3201907018807"))
		})
	}
}

func TestApps_AnAppRimokonDoesntKnowIsFoundInTheTVsList(t *testing.T) {
	// "net" is in Internet's name, which the TV lists first
	h := newTV(t)
	for _, word := range []string{"net", "INTER", "tizen.br"} {
		h.sim.Set(to{"clear": true})
		h.Rimokon("app", word).Want(0, "launched Internet\n", "")
		h.wantLaunches(overREST("org.tizen.browser"))
	}
}

func TestApps_AnAppsWholeNameOrIDWinsOverPartOfAnothers(t *testing.T) {
	// In any case, and though the other comes first in the list (Rimokon sorts it by name)
	h := newTV(t)
	h.sim.Set(to{"apps": [][]any{{"com.radioplus", "Car Radio", 2}, {"Com.Radio", "Radio", 2}}})
	for _, word := range []string{"rADIO", "com.rADIO"} {
		h.sim.Set(to{"clear": true})
		h.Rimokon("app", word).Want(0, "launched Radio\n", "")
		h.wantLaunches(overREST("Com.Radio"))
	}
}

func TestApps_AKnownAppTheTVHasnt(t *testing.T) {
	t.Parallel()
	for what, changes := range map[string]to{"listed": {}, "not listed": unlisted, "an error": listError} {
		t.Run(what, func(t *testing.T) {
			h := newTV(t)
			h.sim.Set(changes)
			h.Rimokon("app", "disney").Want(1, "", doesntHave("Disney+"))
			h.wantProbes("3202204027038", "3202009021709", "3201901017640")
			h.wantLaunches()
			h.wantListAsks(1)
		})
	}
}

func TestApps_ATVThatWontListIsAskedOnce(t *testing.T) {
	// The next app it hasn't isn't kept waiting for a list
	h := newTV(t)
	h.sim.Set(unlisted)
	h.Rimokon("app", "disney").Want(1, "", doesntHave("Disney+"))
	h.Rimokon("app", "hulu").Want(1, "", doesntHave("Hulu"))
	h.wantListAsks(1)
	// A TV that answers is one that lists them again (rimokon apps --all always asks)
	h.sim.Set(to{"list_apps": true})
	h.Rimokon("apps", "--all").Want(0, table(listed), "")
	h.Rimokon("app", "disney").Want(1, "", doesntHave("Disney+"))
	h.wantListAsks(3)
}

func TestApps_AnAppWithNoName(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"apps": [][]any{{"com.example.noname", nil, 2}, {"3201907018807", "Netflix", 2}}})
	h.Rimokon("apps", "--all").Want(0, table([]app{{"com.example.noname", ""}, {"3201907018807", "Netflix"}}), "")
}

func TestApps_OneIDOfAKnownApp(t *testing.T) {
	h := newTV(t)
	h.Rimokon("app", "3201512006785").Want(1, "", doesntHave("Prime Video"))
	h.wantProbes()
}

func TestApps_ARawID(t *testing.T) {
	h := newTV(t)
	h.Rimokon("app", "com.example.nope").Want(1, "", doesntHave("com.example.nope"))
	// what can't be an ID isn't made part of an address to ask the TV at
	for _, odd := range []string{"../x", "a/b", "x?y=1", "100%", "no such app"} {
		h.Rimokon("app", odd).Want(1, "", doesntHave(odd))
	}
	h.wantProbes()
	h.wantLaunches()
}

func TestApps_TheTVOff(t *testing.T) {
	h := newTV(t)
	h.noMAC()
	h.sim.Set(to{"power": "standby"})
	h.with(noWOL).Rimokon("app", "netflix").Want(1, "",
		"rimokon: no MAC address saved yet; run rimokon status once while the TV is on\n")
	h.wantProbes()
	h.wantLaunches()
}

// A TV that answers nothing at all, at an address where there's none, with no MAC to wake it
// by: the launch says so at once, as it did before rimokon app woke a TV (#391), not that the
// MAC is missing.
func TestApps_ATVThatIsntThere(t *testing.T) {
	for name, host := range map[string]func(*testing.T) string{"refused": refused, "dropped": dropped} {
		t.Run(name, func(t *testing.T) {
			h := newTV(t)
			at := host(t)
			h.ConfigTOML("default = 'living'\n[tv.living]\nkind = 'samsung'\nhost = '" + (at) + "'\n")
			began := time.Now()
			h.with(noWOL).Rimokon("app", "netflix").Want(1, "", "rimokon: couldn't launch Netflix: TV unreachable or feature not supported on this model.\n")
			if took := time.Since(began); took > 15*time.Second {
				t.Errorf("it took %v to say so", took)
			}
		})
	}
}

// With a MAC saved, a TV that answers nothing may be in deep standby: it's woken, but if it
// still answers nothing, rimokon gives up long before the minute a TV that answered gets to come
// on (#391).
func TestApps_ATVThatIsntThereWithAMAC(t *testing.T) {
	for name, host := range map[string]func(*testing.T) string{"refused": refused, "dropped": dropped} {
		t.Run(name, func(t *testing.T) {
			h := newTV(t)
			at := host(t)
			h.tv(at)
			began := time.Now()
			h.with(noWOL).Rimokon("app", "netflix").Want(1, "the TV is off: turning it on\n", "rimokon: the TV "+
				"didn't answer, even after Wake-on-LAN; check its address, and that it's on the network\n")
			if took := time.Since(began); took > 30*time.Second {
				t.Errorf("it took %v to give up", took)
			}
		})
	}
}

// refused is an address where nothing listens: a connection is refused at once (Linux's
// loopback; a host that's up without the TV's ports).
func refused(*testing.T) string { return nowhere }

// dropped is an address where nothing ever answers, as a TV at an old DHCP address that
// packets now go nowhere for (macOS's 127.0.0.9 isn't on lo0, so it drops them): its ports
// take connections and never say anything, so each request waits for its timeout.
func dropped(t *testing.T) string {
	t.Helper()
	if contract.OneLoopback() { // the simulator has 127.0.0.1's ports
		if runtime.GOOS == "darwin" {
			return nowhere // not on lo0: macOS drops what's sent to it
		}
		t.Skip(contract.TwoSimulators)
	}
	host := contract.Loopback(t, samsung.Ports[:3]...)
	for _, port := range samsung.Ports[:3] {
		l, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			t.Fatal(err)
		}
		var mu sync.Mutex
		var held []net.Conn
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				mu.Lock()
				held = append(held, c)
				mu.Unlock()
			}
		}()
		t.Cleanup(func() {
			l.Close()
			mu.Lock()
			defer mu.Unlock()
			for _, c := range held {
				c.Close()
			}
		})
	}
	return host
}

// After waking, the app is looked for only once the TV's remote (TLS) port, which also serves
// its apps, takes connections: a TV coming on answers REST before that (#391).
func TestApps_WaitsForTheAppPortAfterWaking(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"power": "standby", "tls_delay_ms": 2500})
	p := h.with(noWOL).Start("app", "netflix")
	p.CloseInput()
	const waking = "the TV is off: turning it on\n"
	h.Until("the wake notice", func() bool { return p.Out() == waking || p.Ended() })
	h.sim.Set(to{"power": "on"})
	p.Wait().Want(0, waking+"launched Netflix\n", "")
	h.wantLaunches(overREST("3201907018807"))
}

func TestApps_WakesBeforeLookingForTheApp(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"power": "standby"})
	p := h.with(noWOL).Start("tv", "app", "netflix")
	p.CloseInput()
	const waking = "the TV is off: turning it on\n"
	h.Until("the wake notice", func() bool { return p.Out() == waking || p.Ended() })
	if p.Out() != waking {
		t.Fatalf("stdout %q, stderr %q; want %q", p.Out(), p.Err(), waking)
	}
	h.wantProbes()
	h.wantLaunches()
	h.sim.Set(to{"power": "on"})
	p.Wait().Want(0, waking+"launched Netflix\n", "")
	h.wantProbes("3201907018807")
	h.wantLaunches(overREST("3201907018807"))
}

func TestApps_InterruptWhileWakingDoesNotLaunch(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"power": "standby"})
	p := h.with(noWOL).Start("tv", "app", "netflix")
	p.CloseInput()
	const waking = "the TV is off: turning it on\n"
	h.Until("the wake notice", func() bool { return p.Out() == waking || p.Ended() })
	if p.Out() != waking {
		t.Fatalf("stdout %q, stderr %q; want %q", p.Out(), p.Err(), waking)
	}
	p.CtrlC()
	p.Wait().Want(-int(syscall.SIGINT), waking, "")
	h.wantProbes()
	h.wantLaunches()
}

// inSDB is a home whose TV, at the address at, is set up to have its apps listed by sdb, which a stand-in does
// for the simulator's. The TV doesn't list them itself, as many don't.
func inSDB(t *testing.T, at string) *home {
	t.Helper()
	h := newTV(t)
	h.withSDB(cmp.Or(at, h.host))
	h.sim.Set(unlisted)
	return h
}

func (h *home) withSDB(at string) {
	h.t.Helper()
	h.ConfigTOML("default = 'living'\n[tv.living]\nsdb = true\nkind = 'samsung'\nhost = '" + at + "'\n")
	h.Stub("sdb", `echo run >>"$HOME/sdb-runs"
[ "$*" = "-s `+h.host+`:26101 shell 0 vd_applist" ] || exit 2
cat <<'LIST'
get app list...
apps count: 2
------------------------------------
--------------app_id =756200000001-------------
--------------app_title =Cinema-------------
--------------app_tizen_id =ExampleOne.Cinema-------------
------------------------------------
--------------app_id =-------------
--------------app_title =-------------
--------------app_tizen_id =ExampleTwo.SideLoad-------------
------------------------------------
LIST`)
}

func (h *home) wantSDBRuns(n int) {
	h.t.Helper()
	b, _ := os.ReadFile(h.Path("sdb-runs"))
	if got := strings.Count(string(b), "\n"); got != n {
		h.t.Errorf("sdb ran %d times, want %d", got, n)
	}
}

func TestApps_SDBListsOnlyTheConfiguredDevice(t *testing.T) {
	h := inSDB(t, "")
	h.Rimokon("apps", "--all").Want(0, table([]app{{"756200000001", "Cinema"},
		{"ExampleTwo.SideLoad", "ExampleTwo.SideLoad"}}), "")
	h.wantListAsks(0)
}

// What `rimokon apps --all` shows opens by its name, also when only sdb lists it (#270).
func TestApps_AnAppThatOnlySDBLists(t *testing.T) {
	h := inSDB(t, "")
	h.sim.Set(to{"apps": [][]any{{"756200000001", "Cinema", 2}, {"ExampleTwo.SideLoad", "Side", 2}, {"3201907018807", "Netflix", 2}}})
	for _, tt := range [][3]string{{"cinema", "Cinema", "756200000001"}, {"CINE", "Cinema", "756200000001"},
		{"756200000001", "Cinema", "756200000001"}, {"sideload", "ExampleTwo.SideLoad", "ExampleTwo.SideLoad"}} {
		h.sim.Set(to{"clear": true})
		h.Rimokon("app", tt[0]).Want(0, "launched "+tt[1]+"\n", "")
		h.wantLaunches(overREST(tt[2]))
	}
	h.wantSDBRuns(4)
	h.Rimokon("app", "netflix").Want(0, "launched Netflix\n", "") // the TV has it by an ID that Rimokon knows
	h.wantSDBRuns(4)
	h.wantListAsks(0)
}

// Whether a TV opens an app that has only a Tizen ID isn't known. One that says it hasn't it contradicts
// `rimokon apps --all`, so the message says who says what.
func TestApps_AnAppThatSDBListsButTheTVDoesntOpen(t *testing.T) {
	h := inSDB(t, "")
	h.Rimokon("app", "sideload").Want(1, "", "rimokon: sdb lists ExampleTwo.SideLoad, but the TV says that it doesn't have it; "+
		"open it with the TV's own remote\n")
	h.wantLaunches()
}

// Without sdb's list the TV's own is asked, as for a TV that isn't set up for sdb, and what sdb says is told
// only when the app isn't found.
func TestApps_SDBThatDoesntListForAnApp(t *testing.T) {
	t.Parallel()
	for what, tt := range map[string]struct{ sdb, why string }{
		"not connected": {"echo 'error: target not found' >&2; exit 1", "sdb couldn't list apps; check Developer Mode and make sure this TV is connected in sdb"},
		"half a list":   {"echo 'apps count: 2'", "sdb didn't return a complete app list; check that the TV supports vd_applist"},
	} {
		t.Run(what, func(t *testing.T) {
			h := inSDB(t, "")
			h.Stub("sdb", tt.sdb)
			h.sim.Set(to{"list_apps": true})
			h.Rimokon("app", "tizen.br").Want(0, "launched Internet\n", "")
			h.wantLaunches(overREST("org.tizen.browser"))
			h.Rimokon("app", "cinema").Want(1, "", "rimokon: can't find cinema on the TV: "+tt.why+"\n")
			h.sim.Set(unlisted)
			h.Rimokon("app", "disney").Want(1, "", "rimokon: can't find Disney+ on the TV: "+tt.why+"\n")
			h.Rimokon("app", "disney").Want(1, "", "rimokon: can't find Disney+ on the TV: "+tt.why+"\n") // not asked again
			h.wantListAsks(3)
		})
	}
}

// sdb is connected to the TV in the config, so it isn't asked about another one.
func TestApps_AnAppOnAnotherTVThanSDBs(t *testing.T) {
	h := inSDB(t, nowhere)
	h.with("RIMOKON_SAMSUNG_HOST="+h.host).Rimokon("app", "cinema").Want(1, "", doesntHave("cinema"))
	h.wantSDBRuns(0)
}

func TestApps_SDBDoesNotTreatAClosedConnectionAsAnEmptyList(t *testing.T) {
	h := newTV(t)
	h.ConfigTOML("default = 'living'\n[tv.living]\nsdb = true\nkind = 'samsung'\nhost = '" + (h.host) + "'\n")
	h.Stub("sdb", "echo closed")
	h.Rimokon("apps", "--all").Want(1, "", "rimokon: sdb didn't return a complete app list; check that the TV supports vd_applist\n")
	h.Stub("sdb", "echo 'apps count: 0'")
	h.Rimokon("apps", "--all").Want(0, "", "")
	h.wantListAsks(0)
}

// A list larger than Rimokon reads is said as such, not as sdb failing (#391).
func TestApps_SDBListTooLarge(t *testing.T) {
	h := newTV(t)
	h.ConfigTOML("default = 'living'\n[tv.living]\nsdb = true\nkind = 'samsung'\nhost = '" + (h.host) + "'\n")
	h.Stub("sdb", `head -c 3000000 /dev/zero | tr '\0' x`)
	h.Rimokon("apps", "--all").Want(1, "", "rimokon: sdb's app list is larger than Rimokon reads (2 MiB)\n")
	h.wantListAsks(0)
}

var playsVideo = samsung.Launch{AppID: "111299001912", ActionType: "DEEP_LINK", MetaTag: "v=" + video}

func opens(link string) samsung.Launch {
	return samsung.Launch{AppID: "org.tizen.browser", ActionType: "NATIVE_LAUNCH", MetaTag: link}
}

func TestLinks_YouTube(t *testing.T) {
	h := newTV(t)
	for _, args := range [][]string{{"youtube", "https://youtu.be/" + video}, {"youtube", video}, {"tv", "youtube", video},
		{"tv", "yt", "https://www.youtube.com/watch?v=" + video}} {
		h.sim.Set(to{"clear": true})
		h.Rimokon(args...).Want(0, "", "")
		h.wantLaunches(playsVideo)
	}
}

func TestLinks_YouTubeFromStdin(t *testing.T) {
	h := newTV(t)
	h.input("https://youtu.be/"+video+"\n").Rimokon("youtube", "--stdin").Want(0, "", "")
	h.wantLaunches(playsVideo)
}

func TestLinks_YouTubeUsageAndBadLinks(t *testing.T) {
	h := newTV(t)
	h.Rimokon("youtube", "not a link").Want(2, "", "rimokon: can't find a YouTube video id in the link\n")
	h.Rimokon("tv", "youtube").Want(2, "", "rimokon: usage: rimokon tv youtube <url|id> | --stdin\n")
	h.wantLaunches()
}

func TestLinks_Open(t *testing.T) {
	h := newTV(t)
	for _, cmd := range [][]string{{"open"}, {"tv", "open"}} {
		h.sim.Set(to{"clear": true})
		h.Rimokon(append(slices.Clone(cmd), "https://example.com/x")...).Want(0, "", "")
		h.input("https://example.com/y\n").Rimokon(append(slices.Clone(cmd), "--stdin")...).Want(0, "", "")
		h.wantLaunches(opens("https://example.com/x"), opens("https://example.com/y"))
	}
}

func TestLinks_OpenUsage(t *testing.T) {
	h := newTV(t)
	for _, args := range [][]string{{"open"}, {"tv", "open"}, {"open", "a", "b"}, {"open", "--stdin", "x"}} {
		h.Rimokon(args...).Want(2, "", "rimokon: usage: rimokon tv open <url> | --stdin\n")
	}
	h.wantLaunches()
}

func TestLinks_TheTVOff(t *testing.T) {
	h := newTV(t)
	h.ConfigTOML("default = 'living'\n[tv.living]\nkind = 'samsung'\nhost = '" + nowhere + "'\n") // no MAC to wake it by
	for _, args := range [][]string{{"youtube", video}, {"open", "https://example.com/"}, {"tv", "open", "https://example.com/"}} {
		h.Rimokon(args...).WantMatch(1, "", `rimokon: TV didn't accept it \(.+\)\. Is it on and paired\?\n`)
	}
}

// A video wakes the TV, as an app does (an LG's always did).
func TestLinks_YouTubeWakesTheTV(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"power": "standby"})
	p := h.with(noWOL).Start("youtube", "https://youtu.be/"+video)
	p.CloseInput()
	const waking = "the TV is off: turning it on\n"
	h.Until("the wake notice", func() bool { return p.Out() == waking || p.Ended() })
	h.wantLaunches()
	h.sim.Set(to{"power": "on"})
	p.Wait().Want(0, waking, "")
	h.wantLaunches(playsVideo)
}

// A TV that refuses this computer, or that's in standby: that's what is said, not that it can't list its
// apps. The apps that Rimokon knows are still listed for who has to type a name, with the reason under them.
func TestApps_WhyTheTVGaveNoList(t *testing.T) {
	t.Parallel()
	const guesses = "rimokon: these are the apps that Rimokon knows, not the TV's own list\n"
	didnt := func(why string) string { return "(?s).*rimokon: the TV didn't list its apps" + why }
	listed := func(h *home, why, asJSON string) {
		h.Rimokon("app").WantMatch(0, regexp.QuoteMeta(table(known)), didnt(why)+regexp.QuoteMeta(guesses))
		h.Rimokon("tv", "apps").WantMatch(0, regexp.QuoteMeta(table(known)), didnt(why)+regexp.QuoteMeta(guesses))
		h.Rimokon("tv", "apps", "--json").WantMatch(0, regexp.QuoteMeta(toolJSON(false, known)), didnt(asJSON)+regexp.QuoteMeta(guesses))
	}
	t.Run("in standby", func(t *testing.T) {
		h := newTV(t)
		h.sim.Set(to{"power": "standby"})
		const why = ` \([^)]+\)\. Is it on and paired\?\n`
		h.Rimokon("apps", "--all").WantMatch(1, "", didnt(why))
		h.Rimokon("apps", "--all", "--json").WantMatch(1, "", didnt(why))
		listed(h, why, why)
	})
	t.Run("refusing this computer", func(t *testing.T) {
		h := newTV(t)
		must(t, os.Remove(h.Path(token("living"))))
		h.sim.Set(to{"pairing": "deny"})
		h.Rimokon("apps", "--all").WantMatch(1, "", didnt(regexp.QuoteMeta(refuses)))
		// what a program asks for never has the TV ask
		h.Rimokon("apps", "--all", "--json").Want(1, "", "rimokon: The TV isn't paired. On the computer, run: rimokon pair\n")
		listed(h, regexp.QuoteMeta(refuses), ` \(not paired\)\. Is it on and paired\?\n`)
	})
}
