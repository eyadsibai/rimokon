package caster

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/eyadsibai/rimokon/core/internal/caster/rooms"
	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/demomode"
	"github.com/eyadsibai/rimokon/core/internal/shared/exitcode"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/term"
)

// How cast is told of speakers (#139), and how it asks before it changes anything in them.

// speakerOptions are play's and add's options for speakers.
type speakerOptions struct {
	names  *string // --speakers
	all    bool    // --all-speakers
	yes    string  // --yes, or --yes=KEY, the key of a preview
	asJSON bool    // --json: what has to be asked is printed for a program, which asks
}

func (o speakerOptions) any() bool { return o.names != nil || o.all }

// forSpeakers takes them out of the words of a command.
func forSpeakers(args []string) (rest []string, o speakerOptions, err error) {
	for i := 0; i < len(args); i++ {
		option, value, joined := strings.Cut(args[i], "=")
		switch {
		case option == "--speakers" && !joined:
			if i++; i == len(args) || strings.HasPrefix(args[i], "--") {
				return nil, o, exitcode.Wrong(wantsSpeakers)
			}
			o.names = &args[i]
		case option == "--speakers":
			o.names = &value
		case args[i] == "--all-speakers":
			o.all = true
		case args[i] == "--yes":
			o.yes = rooms.Anything
		case option == "--yes" && value != "":
			o.yes = value
		case args[i] == "--json":
			o.asJSON = true
		default:
			rest = append(rest, args[i])
		}
	}
	if o.names != nil && o.all {
		return nil, o, exitcode.Wrong("--speakers or --all-speakers, not both")
	}
	return rest, o, nil
}

// NamesSpeakers is whether play's words are for speakers, and not for a TV. What's wrong with them, cast says.
func NamesSpeakers(args []string) bool {
	return slices.ContainsFunc(args, func(a string) bool {
		option, _, _ := strings.Cut(a, "=")
		return option == "--speakers" || option == "--all-speakers"
	})
}

// SpeakersIn takes --speakers and --all-speakers out of a command's words. find looks up the ones that are meant, and is nil
// when none are.
func SpeakersIn(args []string) (rest []string, find func() ([]device.SpeakerConfig, error), err error) {
	rest, o, err := forSpeakers(args)
	if err != nil || !o.any() || o.yes != "" || o.asJSON { // those two are words like any other here
		return args, nil, err
	}
	return rest, func() ([]device.SpeakerConfig, error) {
		s, err := chosen(o.names)
		if err != nil {
			return nil, err
		}
		w, err := s.wish()
		return w.Named, err
	}, nil
}

// speakersFor are those that play's words name, nil for none.
func speakersFor(o speakerOptions, onTVs bool) (*speakers, error) {
	switch {
	case !o.any() && o.yes != "":
		return nil, exitcode.Wrong("--yes is for --speakers and --all-speakers: nothing else asks")
	case !o.any() && o.asJSON:
		return nil, exitcode.Wrong("unknown option --json")
	case !o.any():
		return nil, nil
	case onTVs:
		return nil, exitcode.Wrong("a cast plays on speakers or on TVs, not on both: leave out --to and --all, or --speakers and --all-speakers")
	}
	return chosen(o.names)
}

// agrees takes a yes out of the words of a command that starts a queue again: one on speakers may have to change them.
func agrees(cmd string, args []string, opts *jsonv.Object) ([]string, error) {
	if !slices.Contains(startsAgain, cmd) {
		return args, nil
	}
	rest, o, err := forSpeakers(args)
	if err != nil || o.any() {
		return args, nil // as any other word that it doesn't take
	}
	if o.yes != "" {
		opts.Set("yes", o.yes)
	}
	return rest, nil
}

// onSpeakers is whether the queue that there is plays on speakers, or would: its file says so, which a service writes as
// soon as it goes anywhere.
func (c *command) onSpeakers() bool {
	return c.client != nil && demomode.Active() == nil && text(savedQueue(c.client.stateDir).Get("via")) == viaSpeakers
}

const speakersUsage = "usage: rimokon cast speakers <name>,<name>...|--all-speakers [--json]"

// speakers says what a cast to some speakers would change, and changes nothing.
func (c *command) speakers(args []string) error {
	words := slices.DeleteFunc(slices.Clone(args), func(a string) bool { return a == "--json" })
	if len(words) != 1 || strings.HasPrefix(words[0], "-") && words[0] != "--all-speakers" {
		return exitcode.Wrong(speakersUsage)
	}
	names := &words[0]
	if words[0] == "--all-speakers" {
		names = nil
	}
	to, err := chosen(names)
	if err != nil {
		return err
	}
	answer, err := c.client.send("speakers", nil, jsonv.NewObject().Set("speakers", to.object()), nil)
	if err != nil {
		return err
	}
	if e := text(answer.Get("error")); e != "" {
		return errors.New(e)
	}
	preview := jsonv.AsObject(answer.Get("preview"))
	if len(words) < len(args) {
		fmt.Fprintln(c.stdout, jsonv.Dumps(preview, true))
		return nil
	}
	lines := listed(preview.Get("lines"))
	for _, line := range lines {
		fmt.Fprintln(c.stdout, text(line))
	}
	if len(lines) == 0 {
		fmt.Fprintln(c.stdout, "nothing changes in the speakers' groups, and nothing plays there now")
	}
	return nil
}

const volumeUsage = "usage: rimokon cast vol [0-100|up|down] [--json]"

// volume says how loud the speakers of a cast are, each of them, or makes it that.
func (c *command) volume(args []string) error {
	words := slices.DeleteFunc(slices.Clone(args), func(a string) bool { return a == "--json" })
	opts := jsonv.NewObject()
	if len(words) > 0 {
		n, err := strconv.Atoi(words[0])
		switch {
		case words[0] == "up":
			opts.Set("step", 5)
		case words[0] == "down":
			opts.Set("step", -5)
		case err == nil && n >= 0 && n <= 100:
			opts.Set("to", n)
		default:
			return exitcode.Wrong(volumeUsage)
		}
	}
	if len(words) > 1 {
		return exitcode.Wrong(volumeUsage)
	}
	answer, err := c.client.send("vol", nil, opts, nil)
	switch {
	case err != nil:
		return err
	case answer == nil:
		return errors.New("nothing is playing")
	case text(answer.Get("error")) != "":
		return errors.New(text(answer.Get("error")))
	}
	levels := listed(answer.Get("speakers"))
	if len(words) < len(args) {
		fmt.Fprintln(c.stdout, jsonv.Dumps(levels, true))
		return nil
	}
	if len(words) > 0 { // as rimokon vol
		return nil
	}
	width := 0
	for _, l := range levels {
		width = max(width, utf8.RuneCountInString(text(jsonv.AsObject(l).Get("name"))))
	}
	for _, l := range levels {
		name := text(jsonv.AsObject(l).Get("name"))
		fmt.Fprintf(c.stdout, "%s%s  %d\n", name, strings.Repeat(" ", width-utf8.RuneCountInString(name)), int(number(jsonv.AsObject(l).Get("volume"))))
	}
	return nil
}

// unanswered is what has to be asked first when nobody is there to ask: it says what would change, and how to say yes.
type unanswered string

func (u unanswered) Error() string { return string(u) }

// asks has whoever is at the terminal say yes to what a command would change in the speakers, and gives it again with
// that. A program gets the question as JSON, if it wants that, and asks by itself.
func (c *command) asks(cmd string, args []any, opts, answer *jsonv.Object, asJSON bool) (*jsonv.Object, error) {
	var in *bufio.Reader
	for range 3 {
		preview := jsonv.AsObject(answer.Get("asks"))
		if preview == nil {
			return answer, nil
		}
		if asJSON {
			fmt.Fprintln(c.stdout, jsonv.Dumps(preview, true))
			return nil, unanswered(text(answer.Get("error")))
		}
		if in == nil {
			terminal, done := c.attended()
			if terminal == nil {
				return nil, unanswered(text(answer.Get("error")))
			}
			defer done()
			in = bufio.NewReader(terminal)
		}
		for _, line := range listed(preview.Get("lines")) {
			fmt.Fprintln(c.stderr, text(line))
		}
		fmt.Fprint(c.stderr, "Go on? [y/N] ")
		said, _ := in.ReadString('\n') // no answer is a no
		if word := strings.ToLower(strings.TrimSpace(said)); word != "y" && word != "yes" {
			return nil, errors.New("nothing was changed")
		}
		var err error
		if answer, err = c.client.send(cmd, args, opts.Set("yes", text(preview.Get("key"))), c.via); err != nil {
			return nil, err
		}
	}
	return answer, nil
}

// attended is the terminal where somebody can answer a question, nil for none. When the links came on stdin, it's the
// one that the command runs on.
func (c *command) attended() (terminal *os.File, done func()) {
	nothing := func() {}
	switch in, ok := c.stdin.(*os.File); {
	case !isTerminal(c.stderr):
		return nil, nothing
	case ok && isTerminal(in):
		return in, nothing
	case !c.linksCame:
		return nil, nothing
	}
	terminal, err := os.Open("/dev/tty")
	if err != nil {
		return nil, nothing
	}
	return terminal, func() { terminal.Close() }
}

func isTerminal(of any) bool {
	f, ok := of.(*os.File)
	if !ok {
		return false
	}
	_, err := term.Get(f.Fd())
	return err == nil
}

// returnWait is how long a stop waits for the speakers' groups to go back.
const returnWait = 20 * time.Second

// returned waits until the speakers' groups are back after a stop, and says what isn't.
func (c *command) returned(st *jsonv.Object) *jsonv.Object {
	for end := time.Now().Add(returnWait); st.Get("regrouping") == true && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		answer, err := c.client.send("status", nil, nil, nil)
		if err != nil || answer == nil {
			break
		}
		st = jsonv.AsObject(answer.Get("state"))
	}
	return st
}

func stringsIn(list []any) []string {
	var out []string
	for _, v := range list {
		out = append(out, text(v))
	}
	return out
}
