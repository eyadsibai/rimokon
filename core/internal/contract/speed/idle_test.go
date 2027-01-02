//go:build linux

package speed

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/dbus/dbustest"
)

const settle = 5 * time.Second // from the start of what stays until it counts

// desks are what can be open, and asks by itself while nobody presses anything.
var desks = []struct {
	open    string
	remotes int  // windows of the remote
	page    bool // the page on a phone
}{
	{"the bar", 0, false},
	{"the bar and a remote", 1, false},
	{"the bar, two remotes and a phone's page", 2, true},
}

func TestIdle(t *testing.T) {
	seconds, measuring := asked(t, "RIMOKON_MEASURE_IDLE", "how many seconds of each", 30, 3600)
	var table []string
	for _, one := range tvs {
		t.Run(one.name, func(t *testing.T) {
			for _, desk := range desks {
				if !measuring && !desk.page {
					continue // the last one has it all
				}
				t.Run(desk.open, func(t *testing.T) {
					row := one.start(t).idle(desk.remotes, desk.page, time.Duration(seconds)*time.Second)
					table = append(table, fmt.Sprintf("| %s | %s | %s |", one.name, desk.open, row))
				})
			}
		})
	}
	if measuring {
		fmt.Printf("\nA minute in which nobody presses anything, from %d seconds of each\n\n| TV | Open | Processor time | New connections to the TV | Wake-ups | Memory of its own |\n| --- | --- | ---: | ---: | ---: | ---: |\n%s\n\n",
			seconds, strings.Join(table, "\n"))
	}
}

// TestIdle_ConnectionsToTheTV: the phone's own connections are to Rimokon's page, and aren't counted as
// the TV's. A Roku gets a new one for each request, so its list of them says how many it had.
func TestIdle_ConnectionsToTheTV(t *testing.T) {
	contract.Need(t, ownNetwork(t), "in this network, others' connections would count too")
	h := newRoku(t)
	before := h.connections()
	_, look := h.openPage()
	look()
	if got, want := h.connections()-before, int64(h.requests()); got != want || want == 0 {
		t.Errorf("%d connections are counted, and the TV had %d", got, want)
	}
}

// TestUsedBy: the processor time that /proc gives for this process and what it ran is what the system says.
func TestUsedBy(t *testing.T) {
	own := func() time.Duration {
		var self syscall.Rusage
		syscall.Getrusage(syscall.RUSAGE_SELF, &self)
		return time.Duration(self.Utime.Nano() + self.Stime.Nano())
	}
	for own() < 200*time.Millisecond { // it takes some first
	}
	least := own() + byCommands().processor
	u, stays := usedBy("/proc/self")
	most := own() + byCommands().processor
	if !stays || u.processor < least-40*time.Millisecond || u.processor > most { // four numbers, in whole hundredths of a second
		t.Errorf("/proc says %v, and the system %v to %v", u.processor, least, most)
	}
}

// idle has the bar open, with so many of the remote's windows and the page on a phone, for that
// long, and is what that takes in a minute. With no time given, each asks once. They ask as often
// as the windows (apps/linux/Service.qml) and the page (core/internal/web/web.html) do. What the
// windows themselves take isn't in it.
func (h *tv) idle(remotes int, page bool, long time.Duration) (row string) {
	h.t.Helper()
	type timer struct {
		next, every time.Duration
		ask         func()
	}
	runs := func(args ...string) func() { return func() { h.ends(args...) } }

	dbustest.Start(h.t, h.Path("run/bus"), os.Getenv("RIMOKON_CONTRACT_STRICT") != "")
	starters := []*contract.Process{h.Start("mpris")} // what runs commands of its own
	timers := []*timer{{100 * time.Millisecond, 30 * time.Second, runs("status", "--json")}}
	var watches, open []*contract.Process
	for i := range remotes { // opened one after the other, so their timers don't fall together
		watch := h.Program("cast", "watch")
		h.Until("cast watch to say what plays", func() bool { return strings.Contains(watch.Out(), `"state"`) })
		watches, open = append(watches, watch), append(open, h.openRemote())
		after := time.Duration(i) * 1800 * time.Millisecond
		timers = append(timers,
			&timer{after + 1300*time.Millisecond, 5 * time.Second, runs("status", "--json", "--remote-controls")},
			&timer{after + 1500*time.Millisecond, time.Minute, runs("-t", "living", "apps", "--json")})
	}
	if page {
		server, ask := h.openPage()
		starters = append(starters, server)
		timers = append(timers, &timer{700 * time.Millisecond, 4 * time.Second, ask})
	}
	if long > 0 {
		time.Sleep(settle)
	}

	before, commands, connections := h.staying(), byCommands(), h.connections()
	began := time.Now()
	if long == 0 {
		for _, one := range timers {
			one.ask()
		}
	}
	for long > 0 {
		one := slices.MinFunc(timers, func(a, b *timer) int { return cmp.Compare(a.next, b.next) })
		if one.next >= long {
			break
		}
		time.Sleep(time.Until(began.Add(one.next)))
		one.ask()
		one.next += one.every
	}
	time.Sleep(time.Until(began.Add(long)))
	minutes := time.Since(began).Minutes()

	ran := byCommands().since(commands)
	connections = h.connections() - connections
	var stayed use
	for dir, was := range before {
		now, stays := usedBy(dir)
		if !stays {
			continue // a command that was just running: what it took is with what ran it
		}
		took := now.since(was)
		stayed = stayed.and(took)
		words, _ := os.ReadFile(dir + "/cmdline")
		h.t.Logf("%s: %v of processor time, %d wake-ups, %.1f MB", bytes.ReplaceAll(words, []byte{0}, []byte(" ")), took.processor, took.wakes, took.memory)
	}
	for _, p := range slices.Concat(starters, watches, open) {
		if _, counted := before[folder(p)]; !counted || p.Ended() {
			h.t.Errorf("a program that stays isn't in the sum (ended: %v): stdout %q, stderr %q", p.Ended(), p.Out(), p.Err())
		}
	}
	// (what stays may take less than the hundredth of a second in which /proc counts: TestUsedBy)
	if ran.processor <= 0 || ran.wakes <= 0 || stayed.wakes <= 0 || stayed.memory <= 0 || connections <= 0 {
		h.t.Errorf("something wasn't counted: commands %+v, what stays %+v, %d connections", ran, stayed, connections)
	}
	all := ran.and(stayed)

	for _, remote := range open {
		h.t.Logf("the first key through an open remote after that took %.1f ms", ms(h.press(remote)))
		h.closeRemote(remote)
	}
	for _, p := range starters { // how often their commands were woken is only known once they've ended
		own, _ := usedBy(folder(p))
		was := byCommands()
		p.Signal(syscall.SIGTERM)
		if r := p.Wait(); r.Code != 0 && r.Code != -int(syscall.SIGTERM) { // the page's server ends by the signal
			h.t.Errorf("exit %d, stdout %q, stderr %q", r.Code, r.Out, r.Err)
		}
		all.wakes += byCommands().since(was).wakes - own.wakes
	}
	if remotes > 0 {
		h.Run("cast", "quit").Did("", "")
	}
	for _, watch := range watches {
		watch.Wait().Want(0, watch.Out(), "")
	}
	return fmt.Sprintf("%.0f ms | %.0f | %.0f | %.1f MB", ms(all.processor)/minutes, float64(connections)/minutes, float64(all.wakes)/minutes, all.memory)
}

// openPage is the page on a phone: the program that serves it, and one look at the TV through it.
func (h *tv) openPage() (server *contract.Process, ask func()) {
	h.t.Helper()
	server, address := h.WebOnFreePort("127.0.0.1", func(port string) *contract.Process {
		return h.Start("web", "--host", "127.0.0.1", "--port", port)
	})
	cookies, err := cookiejar.New(nil)
	if err != nil {
		h.t.Fatal(err)
	}
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		h.phones.Add(1)
		return new(net.Dialer).DialContext(ctx, network, address)
	}
	browser := &http.Client{Jar: cookies, Timeout: 30 * time.Second, Transport: &http.Transport{DialContext: dial}}
	answers := func(r *http.Response, err error) {
		h.t.Helper()
		if err != nil {
			h.t.Fatal(err)
		}
		defer r.Body.Close()
		if body, err := io.ReadAll(r.Body); err != nil || r.StatusCode != 200 {
			h.t.Fatalf("the phone's page: %s, %v: %.300s", r.Status, err, body)
		}
	}
	answers(browser.Get(regexp.MustCompile(`http://\S+/\?t=\S+`).FindString(server.Out()))) // the link signs it in
	return server, func() {
		h.t.Helper()
		answers(browser.Post("http://"+address+"/api/status", "application/json", strings.NewReader("{}")))
	}
}

// use is what programs have taken so far: processor time, with that of the commands they ran, how
// often they waited and were woken, and the memory that they share with nobody, in MB.
type use struct {
	processor time.Duration
	wakes     int64
	memory    float64
}

func (now use) since(was use) use {
	return use{now.processor - was.processor, now.wakes - was.wakes, now.memory}
}

func (one use) and(other use) use {
	return use{one.processor + other.processor, one.wakes + other.wakes, one.memory + other.memory}
}

// byCommands is what the commands have taken that this test ran and waited for.
func byCommands() use {
	var all syscall.Rusage
	syscall.Getrusage(syscall.RUSAGE_CHILDREN, &all)
	return use{processor: time.Duration(all.Utime.Nano() + all.Stime.Nano()), wakes: all.Nvcsw}
}

// staying are the processes of this home, by their folder in /proc.
func (h *tv) staying() map[string]use {
	all := map[string]use{}
	environs, _ := filepath.Glob("/proc/[0-9]*/environ")
	for _, path := range environs {
		environ, _ := os.ReadFile(path) // (not one of another user's)
		if !slices.Contains(strings.Split(string(environ), "\x00"), "HOME="+h.Dir) {
			continue
		}
		if u, stays := usedBy(filepath.Dir(path)); stays {
			all[filepath.Dir(path)] = u
		}
	}
	return all
}

// folder is a program's in /proc.
func folder(p *contract.Process) string { return fmt.Sprintf("/proc/%d", p.PID()) }

func usedBy(dir string) (u use, stays bool) {
	memory, err := os.ReadFile(dir + "/smaps_rollup")
	stat, err2 := os.ReadFile(dir + "/stat")
	if err != nil || err2 != nil {
		return u, false
	}
	fields := strings.Fields(string(stat[bytes.LastIndexByte(stat, ')')+1:]))
	for _, i := range []int{11, 12, 13, 14} { // in its code and the kernel's, and the same of the commands it ran
		hundredths, _ := strconv.Atoi(fields[i])
		u.processor += time.Duration(hundredths) * 10 * time.Millisecond
	}
	threads, _ := filepath.Glob(dir + "/task/*/status")
	for _, path := range threads {
		thread, _ := os.ReadFile(path)
		u.wakes += number(thread, "voluntary_ctxt_switches")
	}
	u.memory = float64(number(memory, "Pss_Anon")) / 1024
	return u, true
}

// number is what a file of /proc has after a name at the start of a line.
func number(text []byte, name string) int64 {
	found := regexp.MustCompile(`(?m)^` + name + `:\s+(\d+)`).FindSubmatch(text)
	if found == nil {
		return 0
	}
	n, _ := strconv.ParseInt(string(found[1]), 10, 64)
	return n
}

// connections are how many the TV has had: all in this network, but for the phone's to the page.
func (h *tv) connections() int64 { return accepted() - h.phones.Load() }

// accepted is how many TCP connections have been made in this network.
func accepted() int64 {
	text, _ := os.ReadFile("/proc/self/net/snmp")
	var names []string
	for line := range strings.Lines(string(text)) {
		words := strings.Fields(line)
		switch {
		case words[0] != "Tcp:":
		case names == nil:
			names = words
		default:
			n, _ := strconv.ParseInt(words[slices.Index(names, "PassiveOpens")], 10, 64)
			return n
		}
	}
	return 0
}
