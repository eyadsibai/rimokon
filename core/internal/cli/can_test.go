package cli

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// tvWords are the words that rimokon tv takes on a TV of any kind, with what each does. (on, off and cast
// are for more than the TV's own.)
var tvWords = []struct {
	words string
	op    op
	rest  string
}{
	{"", opTVHelp, ""}, {"-h", opTVHelp, ""}, {"--help", opTVHelp, ""}, {"help", opTVHelp, ""},
	{"status", opTVStatus, ""}, {"vol 5", opVol, "5"}, {"volume up", opVol, "up"}, {"mute", opMute, ""}, {"unmute", opUnmute, ""},
	{"input 2", opInput, "2"}, {"hdmi 2", opInput, "2"}, {"apps --json", opTVApps, "--json"}, {"app x", opApp, "x"},
	{"launch x", opApp, "x"}, {"close x", opClose, "x"}, {"open u", opOpen, "u"}, {"youtube search x", opYoutube, "search x"},
	{"yt v", opYoutube, "v"}, {"ytsearch x", opTVYtsearch, "x"}, {"key up", opKey, "up"}, {"remote", opRemote, ""},
	{"pipe", opPipe, ""}, {"notify hi", opNotify, "hi"}, {"screen off", opTVScreen, "off"}, {"type x", opType, "x"},
	{"gridtype x", opGridType, "x"}, {"voice", opTalk, ""}, {"shot", opShot, ""}, {"peek", opPeek, ""}, {"play", opMedia, "play"},
	{"pause", opMedia, "pause"}, {"stop", opMedia, "stop"}, {"ff", opMedia, "ff"}, {"rew", opMedia, "rew"},
	{"next", opMedia, "next"}, {"prev", opMedia, "prev"}, {"pair 127.0.0.9", opPair, "127.0.0.9"},
	{"foreground", opTVForeground, ""}, {"playing --json", opTVPlaying, "--json"}, {"seek 5", opTVSeek, "5"},
	{"devmode renew", opTVDevmode, "renew"}, {"host", opTVHost, ""},
}

func TestEveryKindTakesTheSameWords(t *testing.T) {
	for _, kind := range append(device.Kinds(), "", "invented") {
		own := tvKind(kind).Commands
		for _, c := range tvWords {
			words := strings.Fields(c.words)
			want, rest := c.op, c.rest
			if len(words) > 0 && slices.Contains(own, words[0]) {
				want, rest = opOwnCommand, c.words
			}
			if o, got := parseTV(kind, words); o != want || strings.Join(got, " ") != rest {
				t.Errorf("%q: tv %s: op %d %q, want %d %q", kind, c.words, o, got, want, rest)
			}
		}
		for _, word := range own {
			if o, got := parseTV(kind, []string{word, "x"}); o != opOwnCommand || !slices.Equal(got, []string{word, "x"}) {
				t.Errorf("%q: tv %s, its own: op %d %q", kind, word, o, got)
			}
		}
		for _, words := range []string{"dance", "it's 5", "tv on", "sonos", "speaker", "show x", "test-screen", "find", "adb status"} {
			if slices.Contains(own, strings.Fields(words)[0]) {
				continue
			}
			if o, got := parseTV(kind, strings.Fields(words)); o != opTVUnknown || strings.Join(got, " ") != words {
				t.Errorf("%q: tv %s: op %d %q, want none", kind, words, o, got)
			}
		}
	}
}

// reached is a driver that notes whether anything was asked of its TV.
type reached struct {
	fakeDriver
	kind string
	yes  *bool
}

func (r reached) Info() device.Info { return device.Info{Kind: r.kind, Name: "den", Host: "127.0.0.9"} }
func (r reached) Connect(context.Context, device.PairMode) (device.Session, error) {
	*r.yes = true
	return nil, device.Errorf(device.ErrUnreachable, "reached")
}

// What a kind of TV can't do is said before anything is asked of the TV, in one form for every kind, and
// rimokon explain refuses the same: nothing but what the kind registers of itself decides.
func TestWhatAKindCantDo(t *testing.T) {
	named := screenTestDriver("invented", func(c device.Config) device.Driver { return invented{c} })
	for _, kind := range append(device.Kinds(), named) {
		setupBox(t, "default = 'box'\n[tv.box]\nkind = '"+kind+"'\nhost = '127.0.0.9'\n")
		about := device.About(kind)
		if about.NoNetwork {
			defer func(was func(string) error) { supportedHere = was }(supportedHere)
			supportedHere = func(string) error { return nil } // on a Mac too
		}
		for words, can := range map[string]struct {
			is   bool
			what string
		}{
			"off":                    {about.Remote, "turn off"},
			"tv off":                 {about.Remote, "turn off"},
			"input 1":                {about.Remote && !about.NoInputs, "switch inputs"},
			"key UP":                 {about.Remote, "press keys"},
			"remote":                 {about.Remote, "run a remote"},
			"pipe":                   {about.QuickPipe, "run a pipe"},
			"pair":                   {about.Key != "" || about.SharedKeys != nil, "pair; it works without"},
			"app x":                  {about.OpensApps, "open apps"},
			"close x":                {about.ClosesApps, "close apps"},
			"apps --all":             {about.OpensApps, "list its apps"},
			"tv apps":                {about.OpensApps, "list its apps"},
			"tv foreground":          {about.SaysApp, "say which app is on screen"},
			"tv playing":             {about.Seeks, "say what's playing"},
			"tv seek 5":              {about.Seeks, "seek"},
			"open http://127.0.0.1/": {about.OpensLinks, "open a link"},
			"youtube dQw4w9WgXcQ":    {about.YouTube, "play a YouTube video"},
			"type x":                 {about.TypesText, "type"},
			"gridtype x":             {about.GridTypes, "type on an app's letter grid"},
			"voice":                  {about.Listens, "listen to what you say"},
			"tv voice":               {about.Listens, "listen to what you say"},
			"notify hello":           {about.Messages, "show a message"},
			"shot":                   {about.Screenshots, "take a screenshot"},
			"peek":                   {about.Screenshots, "take a screenshot"},
			"tv screen off":          {about.Blanks, "turn its screen off or on"},
			"tv devmode status":      {about.DevMode, "use LG's Developer Mode"},
			"play":                   {about.MediaKeys, "play or pause what's on it"},
			"stop":                   {about.Stops, "stop what's on it"},
			"rew":                    {about.Winds, "wind what's on it"},
			"tv next":                {about.Skips, "skip to another track"},
			// whatever the command was given: no usage line first
			"close":      {about.ClosesApps, "close apps"},
			"type":       {about.TypesText, "type"},
			"notify":     {about.Messages, "show a message"},
			"shot x.txt": {about.Screenshots, "take a screenshot"},
			"tv screen":  {about.Blanks, "turn its screen off or on"},
			"peek abc":   {about.Screenshots, "take a screenshot"},
			"vol 20":     {true, ""},
			"mute":       {true, ""},
			"tv status":  {true, ""},
		} {
			args := strings.Fields(words)
			o, rest := parse(args)
			if tvForm(args) && !tvOnOff(args) {
				o, rest = parseTV(kind, args[1:])
			}
			var asked bool
			var out, errOut bytes.Buffer
			c := &command{rimokon: &rimokon{stdout: &out, stderr: &errOut}, kind: kind, tv: "box", drv: reached{kind: kind, yes: &asked}}
			said := "rimokon: the den (" + kind + ") can't " + can.what + "\n"
			if !can.is {
				if code := c.dispatch(context.Background(), o, rest, nil); code != 2 || asked || out.Len() != 0 || errOut.String() != said {
					t.Errorf("%s: %s: exit %d, asked the TV: %t, %q %q; want %q", kind, words, code, asked, out.String(), errOut.String(), said)
				}
			} else if what := cant(kind, o, rest); what != "" {
				t.Errorf("%s: %s: can't %s", kind, words, what)
			}
			plan, code := (&rimokon{}).makeExplainPlan(args, "")
			if refused := code == 2 && len(plan.Targets) == 1 && plan.Targets[0].Capability == "unsupported"; refused == can.is {
				t.Errorf("%s: explain %s: exit %d, %+v, and it can: %t", kind, words, code, plan, can.is)
			}
		}
	}
}

// An ability that no command asks for, or a command whose ability no kind of TV has, is a mistake in the table.
func TestEveryAbilityIsSomeKinds(t *testing.T) {
	asked := map[op]bool{opOff: true, opAppsAll: true} // rimokon off, and apps --all
	for _, c := range tvWords {
		asked[c.op] = true
	}
	for o, a := range abilities {
		if !asked[o] {
			t.Errorf("op %d (%s) isn't a word's", o, a.what)
		}
		if !slices.ContainsFunc(device.Kinds(), func(kind string) bool { return a.has(device.About(kind)) }) {
			t.Errorf("no kind can %s", a.what)
		}
	}
}

// A kind's own command that its driver doesn't do after all is an unknown one.
func TestAnOwnCommandWithoutItsDriver(t *testing.T) {
	var out, errOut bytes.Buffer
	c := &command{rimokon: &rimokon{stdout: &out, stderr: &errOut}, kind: "lg", drv: fakeDriver{s: bareTV{}}}
	if code := c.do(context.Background(), opOwnCommand, []string{"find"}, nil); code != 2 || out.Len() != 0 ||
		errOut.String() != "rimokon: unknown command 'find'; see: rimokon tv --help\n" {
		t.Errorf("exit %d, said %q %q", code, out.String(), errOut.String())
	}
}
