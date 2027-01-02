//go:build linux

package linuxapp

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// failing is what a command of the fixture does here: it fails, each time with an exit code that no
// other run has, so that its line in the log can be told from another's. They fail one after the
// other, once the one before is in the log: the app drops lines that come while the log is busy.
const failing = `fails() {
  n=10; until (set -C; printf '%s\n' "$1" > "$HOME/failed-$n") 2>/dev/null; do n=$((n+1)); done
  until [ $n = 10 ] || [ -e "$HOME/logged-$((n-1))" ]; do sleep 0.05; done
  echo "why $n" >&2; exit $n
}
`

// allFail has every command of the windows fail, but for the status, the log and a pipe that's
// written to until it's marked as lost.
func (s *person) allFail() {
	s.t.Helper()
	s.write("fails.sh", failing, 0600)
	s.rimokonIs(`case "$*" in
  "status --json"`, `. "$HOME/fails.sh"
case "$*" in
  "status --json"*|"tv pipe") ;;
  log*) line=$(cat); printf '%s %s\n' "$*" "$line" > "$HOME/new-log"; code=${line#*: exit }; mv "$HOME/new-log" "$HOME/logged-${code%%:*}"; exit 0 ;;
  *) [ "${*%--stdin}" = "$*" ] || cat >/dev/null; fails "rimokon $*" ;;
esac
case "$*" in
  "status --json"`)
	s.rimokonIs(pipeReads, pipeReads+`[ "$line" != "mark lost" ] || fails "rimokon tv pipe"`+"\n")
	s.write("cast", `#!/bin/sh
. "$HOME/fails.sh"
[ "$1" != thumbs ] || exit 0
[ "${*%--stdin}" = "$*" ] || cat >/dev/null
fails "rimokon cast $*"
`, 0755)
	path, err := exec.LookPath("mv")
	if err != nil {
		s.t.Fatal(err)
	}
	if err := os.Symlink(path, filepath.Join(s.home, "bin", "mv")); err != nil {
		s.t.Fatal(err)
	}
}

// failed is every command that failed so far, in order, the first with exit code 10.
func (s *person) failed() []string {
	var all []string
	for n := 10; s.exists(fmt.Sprint("failed-", n)); n++ {
		b, _ := os.ReadFile(filepath.Join(s.home, fmt.Sprint("failed-", n)))
		all = append(all, strings.TrimSpace(string(b)))
	}
	return all
}

var inTheLog = regexp.MustCompile(`^log plugin WARN --stdin (.+): exit (\d+)(?:: why (\d+))?\n$`)

// A command that a window runs by itself or for somebody leaves a line in the log when it fails: what
// it was, in the program's own words, and how it ended.
func TestWhatFailsInAWindowIsLogged(t *testing.T) {
	t.Parallel()
	for _, at := range []string{"remote", "cast"} {
		t.Run(at, func(t *testing.T) {
			t.Parallel()
			s := newPerson(t, onKind(t, "lg")) // which can search YouTube on the TV
			s.allFail()
			s.at = at
			s.opens()
			// The caster follows what's cast, and so does the app
			want := []string{"rimokon cast watch", "rimokon cast watch", "rimokon cast videos", "rimokon library list --json"}
			if at == "remote" {
				want = []string{"rimokon cast watch", "rimokon apps --json", "rimokon tv youtube --stdin", "rimokon tv ytsearch --stdin", "rimokon youtube search --on-tv --stdin", "rimokon tv pipe"}
				s.types("/")
				s.pastes(aVideo)
				s.types("⏎")
				s.until("the video", func() bool { return slices.Contains(s.failed(), "rimokon tv youtube --stdin") })
				s.pastes("cats")
				s.types("⏎")
				s.until("the search", func() bool { return slices.Contains(s.failed(), "rimokon tv ytsearch --stdin") })
				s.types("/") // the keyboard went to what it found
				s.pastes("cats")
				s.types("⇧⏎")
				s.until("the search on the TV", func() bool { return slices.Contains(s.failed(), "rimokon youtube search --on-tv --stdin") })
				s.done("testMark", "lost")
			}
			var failed []string
			s.until(fmt.Sprintf("failures of %q", want), func() bool {
				failed = s.failed()
				left := slices.Clone(failed)
				for _, command := range want {
					i := slices.Index(left, command)
					if i < 0 {
						return false
					}
					left = slices.Delete(left, i, i+1)
				}
				return true
			})
			for i, command := range failed {
				n := i + 10
				s.until(fmt.Sprintf("line in the log of %q, which ended with %d", command, n), func() bool { return s.exists(fmt.Sprint("logged-", n)) })
				b, err := os.ReadFile(filepath.Join(s.home, fmt.Sprint("logged-", n)))
				if err != nil {
					t.Fatal(err)
				}
				m := inTheLog.FindStringSubmatch(string(b))
				if m == nil || m[2] != fmt.Sprint(n) || m[3] != "" && m[3] != m[2] || !strings.HasPrefix(command+" ", m[1]+" ") {
					t.Errorf("%q, which ended with %d, is in the log as %q", command, n, b)
				}
			}
			s.closes("close")
		})
	}
}

// The caster's window follows what's cast with a command of its own. One that fails at once is started
// again less and less often, up to once a minute, and one that ran for a while soon. Exit code 78, which
// v0.13 stopped at, is a failure like any other.
func TestTheWindowFollowsTheCasterLessOftenWhileItCant(t *testing.T) {
	t.Parallel()
	s := newPerson(t, fakeStatus)
	s.castIs("; else sleep 0.05; fi; done", `; elif [ -e "$HOME/no-caster" ]; then exit 78; else sleep 0.05; fi; done`)
	s.write("no-caster", "", 0600)
	s.at = "cast"
	s.opens()
	for try, wait := range []string{"4000", "8000", "16000", "32000", "60000", "60000"} {
		s.until(fmt.Sprintf("try %d, and a wait of %s ms", try+1, wait), func() bool { out, err := s.ipc("testWaits"); return err == nil && out == wait })
		if try == 5 {
			break
		}
		s.done("testPasses")
	}
	if err := os.Remove(filepath.Join(s.home, "no-caster")); err != nil {
		t.Fatal(err)
	}
	s.done("testPasses")
	s.says("cast", `{"state":"playing","title":"Ferry","queue":[],"index":-1,"position":3,"duration":100}`)
	s.sees("cast", "what plays, once it can", func(l looked) bool { return l.text("Ferry") })
	s.done("testLongAgo")
	s.write("no-caster", "", 0600)
	s.until("a short wait", func() bool { out, err := s.ipc("testWaits"); return err == nil && out == "2000" })
	s.quit()
}

// What the TV can't do is said at the remote's top, whole: why, and what to do about it, takes more than
// a line. It stays long enough to be read, and then what's on is back.
func TestWhatTheTVRefusesIsSaidInFull(t *testing.T) {
	t.Parallel()
	// The program's own words, for a TV over HDMI-CEC
	const why = "volume limit is 25 right now, and the volume is 20; one press can turn it up by 7, which won't fit; the volume limit works only with equal, constant steps"
	en := appWords(t, "en")
	s := newPerson(t, onKind(t, "cec"))
	s.rimokonIs(pipeReads, pipeReads+`[ "$line" != "key VOLUMEUP" ] || echo "rimokon: pipe: key: `+why+`" >&2`+"\n")
	s.opens()
	tips := s.tips()
	louder := slices.IndexFunc(tips, func(c control) bool { return c.Words == en["remote.key.volumeUp"] })
	if louder < 0 {
		t.Fatalf("no button turns it up: %v", tips)
	}
	s.clicks(tips[louder])
	s.does("a click on the volume", deed{sends: "key VOLUMEUP"})
	s.sees("remote", "why it stays as it is", func(l looked) bool { return l.text(why) })
	if cut, err := s.ipc("testCut", "remote"); err != nil || strings.Contains(cut, why) {
		t.Errorf("only its beginning can be read: %s (%v)", cut, err)
	}
	waits, err := s.ipc("testPipeWaits")
	stays, _ := strconv.Atoi(waits)
	if reading := len(why) * 50; err != nil || stays < reading || stays > 6*reading { // 20 letters a second is fast
		t.Errorf("it stays for %q ms (%v), and to read it takes %d", waits, err, reading)
	}
	s.done("testPipePasses")
	s.sees("remote", "what's on", func(l looked) bool {
		return !l.text(why) && l.text(strings.Replace(en["remote.status.onApp"].(string), "%1", "Home", 1))
	})
	s.quit()
}
