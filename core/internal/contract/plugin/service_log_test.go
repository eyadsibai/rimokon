//go:build linux || darwin

package plugin

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// Everything that the service runs leaves a line in the program's log when it fails: the words of
// the command that are the program's own, how it ended and its last words.
func TestEveryFailureOfTheServiceIsLogged(t *testing.T) {
	inBoth(t, func(t *testing.T, s *aService) {
		type failure struct{ does, runs, logs string }
		all := []failure{
			{"service.refresh()", "*'status --json'*", "status --json: exit %d"}, // what it said is never copied
			// Somebody's own name for something isn't the program's word
			{`service.runScene("date_night")`, "*date_night", "…: exit %d: why"},
			{"service.askGroup()", "*'speaker group --json'", "speaker group: exit %d"},
		}
		if s.folder.name == "bar" {
			all = append(all, failure{`service.openShow("family_night")`, "*show*", "show …: exit %d: why"},
				failure{"service.checkWindows()", "'remote --window --check'", "remote …: exit %d: why"}, failure{"service.openRemote()", "*'remote --window'", "remote …: exit %d: why"})
		} else {
			all = append(all,
				failure{"service.watchCast = true", "cast*watch", "cast watch: exit %d"},
				failure{"service.refreshVideos()", "cast*videos", "cast videos: exit %d"},
				failure{"service.refreshApps(true)", "*'apps --json'", "apps --json: exit %d"},
				failure{"service.toggleInputs()", "*'tv input --json'", "tv input: exit %d"},
				failure{`service.castInput(["add"], ["/films/private.mkv"])`, "*'cast add --stdin'", "cast add: exit %d"},
			)
		}
		for _, deed := range s.deeds() {
			words := strings.Fields(deed.runs)
			all = append(all, failure{deed.does, "*'" + deed.runs + "'", strings.Join(words[:min(2, len(words))], " ") + ": exit %d: why"})
		}
		s.all["contextual"] = map[string]any{"target": "den", "route": "tv", "controls": []map[string]any{{"action": "inputs", "enabled": true}}}
		s.statusComes(nil)
		for i, f := range all {
			code := i + 10 // each its own, to know its line by
			s.answer(f.runs, fmt.Sprintf("echo why >&2; exit %d", code))
			s.js(f.does)
			s.isLogged("WARN " + fmt.Sprintf(f.logs, code))
			s.answers = s.answers[1:]
			s.until("service.refresh(); service.busy", false)
		}
		if text := strings.Join(s.logged(), "\n"); regexp.MustCompile(`date_night|family_night|private`).MatchString(text) {
			t.Errorf("the log has somebody's own words: %s", text)
		}
		// None that it can start is left out here, but the notice to the widget, whose answer is nobody's
		if s.folder.name == "bar" {
			s.answer("mpris", "exit 9")
			s.is("service.settings = ({mediaKeys: false}); service.settings = ({mediaKeys: true}); service.mediaKeys", true)
			s.isLogged("WARN mpris: exit 9")
			s.is("processes().filter(it => !it.command.length).length", 0)
		} else {
			s.is("processes().filter(it => !it.command.length).length", 1)
		}
	})
}

// A line that comes again within a minute isn't sent again: how often it came is, with the next one
// that is sent. After that minute the same line is, as it still goes on. A line is one line, whatever
// is in it.
func TestALineThatComesAgainIsCounted(t *testing.T) {
	inBoth(t, func(t *testing.T, s *aService) {
		logs := func(code string, want ...string) {
			t.Helper()
			before := len(s.logged())
			s.js(code)
			s.until("service.logJobs", 0)
			got := s.logged()[before:]
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Errorf("%s: logged %q, want %q", code, got, want)
			}
		}
		logs(`for (let i = 0; i < 5; i++) service.log("WARN", "the same\nagain")`, "WARN the same again")
		logs(`service.log("ERROR", "another")`, "ERROR another", "WARN the last line was repeated 4 more times")
		logs(`service.log("ERROR", "another"); service.lastLoggedAt -= 60000; service.log("ERROR", "another")`,
			"ERROR another", "ERROR the last line was repeated 1 more times")
	})
}

// What goes on by itself and fails at once is started again less and less often. The app follows
// what's cast until nobody looks any more; the widget's media keys are given up after six tries.
// That's so with every exit code: 78, after which v0.13 waited for somebody to convert the settings, is none of its own.
func TestWhatFailsAtOnceIsTriedLessOften(t *testing.T) {
	inBoth(t, func(t *testing.T, s *aService) {
		name, starts, most := "watch", "service.watchCast = true", 60000
		if s.folder.name == "bar" {
			name, starts, most = "mpris", "service.settings = ({mediaKeys: false}); service.settings = ({mediaKeys: true})", 600000
		}
		times := func() (n int) {
			for _, line := range s.lines("ran") {
				if strings.HasSuffix(line, name) {
					n++
				}
			}
			return n
		}
		runs := fmt.Sprintf("processes().some(it => it.running && it.command.includes(%q))", name)
		if s.folder.name == "bar" { // it has the media keys as soon as it's there, and ends at once: another has them
			s.waitFor("media keys", func() bool { return times() == 1 })
		}
		s.until(runs, false)
		before := times()
		s.answer("*"+name, "exit 78")
		s.js(starts)
		var waits []int
		for range 8 {
			s.until(runs, false)
			var next []int
			if err := json.Unmarshal([]byte(s.js("waits()")), &next); err != nil || len(next) > 1 {
				t.Fatalf("it waits for %v (%v)", next, err)
			}
			if len(next) == 0 {
				break
			}
			if n := len(waits); next[0] > most || n > 0 && next[0] <= waits[n-1] && next[0] != most {
				t.Fatalf("it waits %d ms after %v", next[0], waits)
			}
			waits = append(waits, next[0])
			s.js(fmt.Sprintf("after(%d)", most))
		}
		if s.folder.name == "bar" {
			s.statusComes(nil)
			if s.is(runs, false); len(waits) != 6 {
				t.Errorf("it waits %v ms between the tries, and then gives up", waits)
			}
		} else {
			if len(waits) != 8 || waits[7] != most {
				t.Errorf("it waits %v ms between the tries", waits)
			}
			// One that ran for a while is started again soon
			s.until("waits()", []int{most})
			s.answer("*watch", "stays; exit 78")
			s.js(fmt.Sprintf("after(%d)", most))
			s.waitFor("one that goes on", func() bool { return times() == before+10 })
			s.js("processes().find(it => it.command.includes('watch')).startedAt -= 10000")
			s.letsGo()
			s.until("waits()", []int{2000})
		}
		s.js(`service.log("WARN", "another")`)
		s.isLogged(fmt.Sprintf("WARN the last line was repeated %d more times", times()-before-1))
	})
}

// The log names every command of the program in full, and hides what isn't one.
func TestTheLogKnowsEveryCommand(t *testing.T) {
	help := contract.New(t).Rimokon("help", "all")
	help.DidMatch(`(?s).*\n  rimokon tvs .*`, "")
	commands := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^ *rimokon ([a-z][a-z-]*(?:\|[a-z-]+| \| [a-z-]+)*)`).FindAllStringSubmatch(help.Out, -1) {
		for _, command := range strings.Split(m[1], "|") {
			commands[strings.TrimSpace(command)] = true
		}
	}
	if len(commands) < 50 {
		t.Fatalf("the help names only %v", keys(commands))
	}
	inBoth(t, func(t *testing.T, s *aService) {
		var hidden []string
		for _, command := range keys(commands) {
			if s.js(fmt.Sprintf(`service.commandWords(["/usr/bin/rimokon", "-t", "=den", %q])`, command)) != fmt.Sprintf("%q", "rimokon "+command) {
				hidden = append(hidden, command)
			}
		}
		if len(hidden) > 0 {
			t.Errorf("the log wouldn't name %q", hidden)
		}
		s.is(`service.commandWords(["rimokon", "den", "mute"])`, "rimokon …") // nor what comes after that
	})
}
