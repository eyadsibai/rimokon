//go:build linux

package linuxapp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The remote's height: a TV's controls fill 780, and a speaker's few get a window that fits them.
// Offscreen, Qt gives the window the size it asks for, as a desktop does with a floating one; a
// tiling desktop's own size is another height given to it.

type sized struct {
	Height, Least, Most, Width float64
	Heights                    []float64 // every height it had since the last look
	Top, Bottom, Wide          float64   // the speaker's controls: where they begin and end, and how wide they are
	Picker                     float64   // where the choice of a device begins
	Keys                       float64   // the height that the keys' help needs, while it's shown
}

const noLimit = 16777215

// edit changes one place in the test's own copy of the app.
func (s *controls) edit(file, old, with string) {
	s.t.Helper()
	path := filepath.Join(s.app, file)
	b, err := os.ReadFile(path)
	if err != nil {
		s.t.Fatal(err)
	}
	if strings.Count(string(b), old) != 1 {
		s.t.Fatalf("not one %q in %s", old, file)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(b), old, with, 1)), 0600); err != nil {
		s.t.Fatal(err)
	}
}

func newSized(t *testing.T) *controls {
	t.Helper()
	s := newSpeakerRemote(t)
	s.edit("RemoteWindow.qml", "  function key(name) {", `  property var testHeights: []
  Connections { target: win; function onHeightChanged() { win.testHeights = win.testHeights.concat([win.height]) } }
  function testSize() {
    let volume = volumeSlider.parent, top = volume.mapToItem(scope, 0, 0).y
    let picker = Array.from(card.children).find(item => item.visible && item.flow !== undefined && item.move !== undefined)
    let is = { picker: picker ? picker.mapToItem(scope, 0, 0).y : 0, height: height, width: width, least: minimumSize.height, most: maximumSize.height, heights: testHeights,
               top: top, bottom: top + volume.height, wide: volume.width, keys: helpShown ? help.needs : 0 }
    testHeights = []
    return JSON.stringify(is)
  }
  function testGiven(size) { scope.Window.window.height = size }
  function key(name) {`)
	s.edit("shell.qml", "    function testHoldPad(): void {", `    function testSize(): string { return remoteLoader.item.testSize() }
    function testGiven(size: int): void { remoteLoader.item.testGiven(size) }
    function testHelp(): int { remoteLoader.item.toggleHelp(); return 1 }
    function testHoldPad(): void {`)
	return s
}

func (s *controls) size() sized {
	s.t.Helper()
	out, err := s.ipc("testSize")
	var is sized
	if err == nil {
		err = json.Unmarshal([]byte(out), &is)
	}
	if err != nil {
		s.t.Fatalf("size: %q (%v)", out, err)
	}
	return is
}

// settles waits for this height, and gives it time to go on changing.
func (s *controls) settles(what string, ok func(sized) bool) (is sized, heights []float64) {
	s.t.Helper()
	s.until(what, func() bool { is = s.size(); heights = append(heights, is.Heights...); return ok(is) })
	time.Sleep(600 * time.Millisecond)
	is = s.size()
	return is, append(heights, is.Heights...)
}

func (s *controls) speakers(on, playback string, den bool) {
	s.t.Helper()
	text := speakerStatus(on, playback, den, "kitchen", "office")
	s.write("speaker-"+on+".json", text, 0600)
}

func (s *controls) picks(name string) {
	s.t.Helper()
	s.one("testPress", "remote", name)
	s.sees("remote", "the question", func(l looked) bool { return slices.Contains(l.Buttons, "Switch to "+name) })
	s.one("testPress", "remote", "Switch to "+name)
}

func (is sized) isATVs() bool { return is.Height == 780 && is.Least == 680 && is.Most >= noLimit }
func (is sized) fits() bool   { return is.Height > 100 && is.Height < 400 && is.Bottom < is.Height }

func TestTheRemoteOpensAsBigAsASpeakerNeeds(t *testing.T) {
	t.Parallel()
	s := newSized(t)
	s.write("status.json", speakerStatus("kitchen", "PLAYING", false, "kitchen", "office"), 0600)
	s.speakers("kitchen", "PLAYING", false)
	s.start("remote", "RIMOKON_TV=")
	s.onSpeaker("kitchen", "Speaker")
	is, heights := s.settles("a small window", sized.fits)
	if slices.ContainsFunc(heights, func(h float64) bool { return h > 400 }) {
		t.Errorf("it opened with a TV's size first: %v", heights)
	}
	if is.Least != is.Height {
		t.Errorf("it can be made too small for its controls: %+v", is)
	}
	s.quit()
}

// A speaker that takes long to answer doesn't keep the window waiting; it grows once it's known that
// the speaker can play and pause.
func TestTheRemoteOpensForASlowSpeaker(t *testing.T) {
	t.Parallel()
	s := newSized(t)
	s.write("status.json", speakerStatus("", "", true, "kitchen", "office"), 0600)
	s.speakers("kitchen", "PLAYING", true)
	s.write("hold-status-den", "", 0600)
	s.start("remote", "RIMOKON_TV=den", "RIMOKON_WINDOW_SPEAKER=kitchen")
	s.until("the status is asked", func() bool { return s.exists("status-started-den") })
	s.sees("remote", "that it's asking", func(l looked) bool { return l.text("Checking…") })
	before, _ := s.settles("a small window", sized.fits)
	s.write("release-status-den", "", 0600)
	s.sees("remote", "Pause", func(l looked) bool { return slices.Contains(l.Buttons, "Pause") })
	if after, heights := s.settles("room for Pause", func(is sized) bool { return is.Height > before.Height+20 }); len(heights) != 1 || !after.fits() {
		t.Errorf("from %v it went %v: %+v", before.Height, heights, after)
	}
	s.quit()
}

func TestTheRemotesSizeFollowsThePicker(t *testing.T) {
	t.Parallel()
	s := newSized(t)
	s.write("status.json", speakerStatus("", "", true, "kitchen", "office"), 0600)
	s.speakers("kitchen", "PLAYING", true)
	s.speakers("office", "", true)
	s.start("remote", "RIMOKON_TV=den")
	s.waitFor("den", func(state appState) bool { return state.Connected })
	if is, _ := s.settles("a TV's size", sized.isATVs); len(is.Heights) != 0 {
		t.Errorf("a TV's remote: %+v", is)
	}
	s.picks("kitchen")
	fit, heights := s.settles("a speaker's size", sized.fits)
	if len(heights) != 1 {
		t.Errorf("from the TV to the speaker its height went %v", heights)
	}
	if fit.Least != fit.Height || fit.Most != fit.Height {
		t.Errorf("a desktop that goes by the limits (Hyprland) wouldn't shrink it: %+v", fit)
	}

	// What the speaker does changes its controls, not the window
	for _, status := range []string{
		speakerStatus("kitchen", "PAUSED_PLAYBACK", true, "kitchen", "office"),
		strings.NewReplacer(`"reachable":true,"volume":25`, `"reachable":false,"volume":null`, `"can_play_pause":true`, `"can_play_pause":false`).Replace(speakerStatus("kitchen", "", true, "kitchen", "office")),
		speakerStatus("kitchen", "PLAYING", true, "kitchen", "office"),
	} {
		s.write("speaker-kitchen.json", status, 0600)
		want := "Pause"
		if strings.Contains(status, "PAUSED") {
			want = "Play"
		} else if strings.Contains(status, `"can_play_pause":false`) {
			want = ""
		}
		s.sees("remote", "the next status", func(l looked) bool {
			return slices.Contains(l.Buttons, "Play") == (want == "Play") && slices.Contains(l.Buttons, "Pause") == (want == "Pause")
		})
	}
	if is, heights := s.settles("the same size", sized.fits); len(heights) != 0 || is.Height != fit.Height {
		t.Errorf("a status changed its height: %v, now %v, it was %v", heights, is.Height, fit.Height)
	}

	// The question has its own room, for as long as it's asked
	s.one("testPress", "remote", "office")
	asked, _ := s.settles("room for the question", func(is sized) bool { return is.Height > fit.Height+50 })
	if asked.Bottom >= asked.Height {
		t.Errorf("asked, the volume is outside the window: %+v", asked)
	}
	s.one("testPress", "remote", "Stay on kitchen")
	s.settles("the size before the question", func(is sized) bool { return is.Height == fit.Height })
	// So have the keys
	s.one("testHelp")
	if is, _ := s.settles("the keys", func(is sized) bool { return is.Keys > 0 }); is.Keys > is.Height {
		t.Errorf("the keys are cut off: %+v", is)
	}
	s.one("testHelp")
	s.settles("the size before the keys", func(is sized) bool { return is.Height == fit.Height })

	s.picks("den")
	s.waitFor("den again", func(state appState) bool { return state.Connected })
	if is, _ := s.settles("a TV's size again", sized.isATVs); !is.isATVs() {
		t.Errorf("back on the TV: %+v", is)
	}
	s.quit()
}

// A tiled window, or one the user made another size, keeps its height; the speaker's controls are
// together in the middle of it, no wider than a hand's reach.
func TestTheRemoteKeepsAHeightItWasGiven(t *testing.T) {
	t.Parallel()
	s := newSized(t)
	s.write("status.json", speakerStatus("", "", true, "kitchen", "office"), 0600)
	s.speakers("kitchen", "PLAYING", true)
	s.start("remote", "RIMOKON_TV=den")
	s.waitFor("den", func(state appState) bool { return state.Connected })
	s.call("testGiven", "1000")
	s.settles("the given size", func(is sized) bool { return is.Height == 1000 })
	s.picks("kitchen")
	s.onSpeaker("kitchen", "Speaker")
	is, heights := s.settles("the speaker", func(is sized) bool { return is.Top > 0 })
	if is.Height != 1000 || len(heights) != 0 || is.Most < noLimit {
		t.Errorf("a window given 1000 went %v: %+v", heights, is)
	}
	if is.Top < 300 || is.Bottom > 700 || is.Wide > 500 {
		t.Errorf("the controls aren't in the middle: %+v", is)
	}
	s.one("testPress", "remote", "office")
	asked := s.sees("remote", "the question", func(l looked) bool { return slices.Contains(l.Buttons, "Stay on kitchen") })
	if !slices.Contains(asked.Buttons, "Pause") {
		t.Errorf("asked, it shows %q", asked.Buttons)
	}
	// The pointer is on the picker: that stays where it is, and the volume makes room below it
	if after, _ := s.settles("the question", func(sized) bool { return true }); after.Picker != is.Picker || after.Top <= is.Top {
		t.Errorf("the question moved the picker from %v to %v", is.Picker, after.Picker)
	}
	s.one("testPress", "remote", "Stay on kitchen")
	s.picks("den")
	s.waitFor("den again", func(state appState) bool { return state.Connected })
	if is, heights := s.settles("the TV", func(is sized) bool { return true }); is.Height != 1000 || len(heights) != 0 {
		t.Errorf("back on the TV a window given 1000 went %v: %+v", heights, is)
	}
	s.quit()
}

// A list on the window changes, and the desktop gives the window another size before it's drawn again. Qt before 6.5.3
// still has the list's old buttons in its columns and rows then, though they're gone, and crashed: the remote opened on a
// small screen and was gone at once (#162).
func TestTheWindowsOutliveAListThatChangedAsTheyWereSized(t *testing.T) {
	s := newSpeakerRemote(t)
	s.write("status.json", strings.Replace(fakeStatus, `"tvs":[`, `"tvs":[{"id":"den","kind":"lg","host":"127.250.250.250","can_cast":true},`, 1), 0600)
	s.write("apps.json", nineApps, 0600)
	s.patch("shell.qml", "    function testHoldPad(): void {", `    function testShorter(surface: string): int {
      let scope = surface === "cast" ? casterLoader.item : remoteLoader.item
      let lists = [], add = function(item) {
        if (item.itemAt !== undefined && item.contentItem === undefined && item.model.length > 0) lists.push(item)
        for (let i = 0; i < item.children.length; i++) add(item.children[i])
      }
      add(scope.contentItem)
      lists.forEach(list => list.model = Array.from(list.model).slice(1))
      let wider = function() { scope.contentItem.Window.window.width += 10 }   // once what the lists had is gone
      Qt.callLater(function() { Qt.callLater(wider) })
      return lists.length
    }
    function testWidth(surface: string): real { return (surface === "cast" ? casterLoader.item : remoteLoader.item).contentItem.Window.window.width }
    function testHoldPad(): void {`)
	s.start("remote")
	s.waitFor("connection", func(state appState) bool { return state.Connected })
	s.call("open", "cast")
	s.waitFor("caster", func(state appState) bool { return slices.Contains(state.Windows, "cast") })
	s.sees("remote", "the apps", func(l looked) bool { return slices.Contains(l.Buttons, "Nine") })
	for surface, least := range map[string]int{"remote": 3, "cast": 3} { // apps, scenes and tabs; sources, TVs and subtitles
		width := func() float64 {
			out, err := s.ipc("testWidth", surface)
			w, _ := strconv.ParseFloat(out, 64)
			if err != nil {
				t.Fatalf("the %s window after a list on it changed: %v, %q\n%s", surface, err, out, s.log())
			}
			return w
		}
		before := width()
		for round := range 3 {
			out, err := s.ipc("testShorter", surface)
			if n, _ := strconv.Atoi(out); err != nil || round == 0 && n < least {
				t.Fatalf("%s: %q lists (%v)\n%s", surface, out, err, s.log())
			}
			s.until("the new size", func() bool { return width() == before+float64(10*(round+1)) })
		}
	}
	s.quit()
}

// Who plays along has its own room, for as long as it's shown. In a window with a given height it's below the
// other controls, and they stay where they are.
func TestTheRemoteMakesRoomForTheGroup(t *testing.T) {
	for _, given := range []bool{false, true} {
		t.Run(fmt.Sprintf("given %t", given), func(t *testing.T) {
			t.Parallel()
			s := newSized(t)
			s.write("status.json", grouping(t, true, true), 0600)
			s.write("speaker-kitchen.json", grouping(t, true, true), 0600)
			s.write("group-kitchen.json", denAlong, 0600)
			s.start("remote", "RIMOKON_TV=")
			s.sees("remote", "the Group button", func(l looked) bool { return slices.Contains(l.Buttons, "Group") })
			if given {
				s.call("testGiven", "1000")
			}
			before, _ := s.settles("the speaker's size", func(is sized) bool { return given && is.Height == 1000 || !given && is.fits() })
			s.one("testPress", "remote", "Group")
			const last = "Also playing along: Bath, Hall"
			s.sees("remote", "who plays along", func(l looked) bool { return l.text(last) })
			open, _ := s.settles("room for the group", func(is sized) bool { return given || is.Height > before.Height+50 })
			l := s.sees("remote", "who plays along", func(l looked) bool { return l.text(last) })
			if at := l.Places[last]; at.Y+at.Height > open.Height || at.Y < open.Bottom {
				t.Errorf("the last line is at %+v in a window %v high", at, open.Height)
			}
			if open.Top != before.Top || open.Picker != before.Picker {
				t.Errorf("it moved the picker from %v to %v, and the volume from %v to %v", before.Picker, open.Picker, before.Top, open.Top)
			}
			s.one("testPress", "remote", "Group")
			if is, _ := s.settles("the size before the group", func(is sized) bool { return is.Height == before.Height }); is.Top != before.Top {
				t.Errorf("closed, the volume is at %v, not %v", is.Top, before.Top)
			}
			s.quit()
		})
	}
}

// With more devices than fit on a line the picker has several, and how many is known only once it's laid out. The
// height that makes, just before the remote opens, is its own too, and not one that somebody gave it.
func TestTheRemoteFollowsInABigHome(t *testing.T) {
	t.Parallel()
	s := newSized(t)
	home := []string{"kitchen", "office", "bathroom", "hall", "garden", "upstairs", "workshop"}
	s.write("status.json", speakerStatus("", "", true, home...), 0600)
	s.write("speaker-kitchen.json", speakerStatus("kitchen", "PLAYING", true, home...), 0600)
	s.start("remote", "RIMOKON_TV=den", "RIMOKON_WINDOW_SPEAKER=kitchen")
	s.onSpeaker("kitchen", "Speaker")
	fit, _ := s.settles("a speaker's size", sized.fits)
	s.one("testPress", "remote", "den")
	s.settles("room for the question", func(is sized) bool { return is.Height > fit.Height+50 })
	s.one("testPress", "remote", "Switch to den")
	s.settles("a TV's size", sized.isATVs)
	s.quit()
}

// A frame that was under way when the remote asked for another height says only then that it's through. A desktop that
// goes by a window's limits (Hyprland) hears of them with the next one, so they have to stay until that.
func TestTheDesktopHearsOfEachHeight(t *testing.T) {
	t.Parallel()
	s := newSized(t)
	s.edit("RemoteWindow.qml", "  function testGiven(size) {", `  property var testTold: []   // the limits, as each frame took them to the desktop
  Connections {
    target: scope.Window.window
    function onAfterAnimating() {
      let now = win.minimumSize.height + " to " + win.maximumSize.height
      if (win.testTold[win.testTold.length - 1] !== now) win.testTold = win.testTold.concat([now])
    }
  }
  Connections { target: win; function onHeightChanged() { if (scope.Window.window) scope.Window.window.frameSwapped() } }
  function testGiven(size) {`)
	s.edit("shell.qml", "    function testHelp(): int {", `    function testTold(): string { return JSON.stringify(remoteLoader.item.testTold) }
    function testHelp(): int {`)
	s.write("status.json", speakerStatus("", "", true, "kitchen", "office"), 0600)
	s.speakers("kitchen", "PLAYING", true)
	s.start("remote", "RIMOKON_TV=den")
	s.waitFor("den", func(state appState) bool { return state.Connected })
	s.picks("kitchen")
	s.settles("a speaker's size", sized.fits)
	s.picks("den")
	s.settles("a TV's size again", sized.isATVs)
	if told, err := s.ipc("testTold"); err != nil || !strings.Contains(told, `"780 to 780","680 to`) {
		t.Errorf("the desktop never heard that it should be 780 high: %s (%v)", told, err)
	}
	s.quit()
}

// At a scale like 1.5 a desktop rounds: a point more or less is still the height that the remote asked for.
func TestAPointMoreIsStillTheRemotesOwnHeight(t *testing.T) {
	t.Parallel()
	s := newSized(t)
	s.write("status.json", speakerStatus("", "", true, "kitchen", "office"), 0600)
	s.speakers("kitchen", "PLAYING", true)
	s.start("remote", "RIMOKON_TV=den")
	s.waitFor("den", func(state appState) bool { return state.Connected })
	s.call("testGiven", "781")
	s.settles("a point more", func(is sized) bool { return is.Height == 781 })
	s.picks("kitchen")
	s.settles("a speaker's size", sized.fits)
	s.quit()
}

// On a low screen a TV's remote is lower too, with a little room round it and a desktop's bar: that's its own height
// there, which it has again after a speaker's. So is it when it opens on a lower screen than the first.
func TestTheRemoteFitsALowScreen(t *testing.T) {
	for name, c := range map[string]struct {
		first, then int // how high the screens are
		want        float64
	}{"800": {800, 0, 734}, "720": {720, 0, 680}, "the second": {1080, 800, 734}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSized(t)
			s.screen(c.first)
			s.edit("RemoteWindow.qml", "  readonly property int screenHeight: screen ?", `  property int testScreen: 0
  readonly property int screenHeight: testScreen > 0 ? testScreen : screen ?`)
			s.edit("shell.qml", "    function testHelp(): int {", `    function testScreen(height: int): void { remoteLoader.item.testScreen = height }
    function testHelp(): int {`)
			s.write("status.json", speakerStatus("", "", true, "kitchen", "office"), 0600)
			s.speakers("kitchen", "PLAYING", true)
			s.start("remote", "RIMOKON_TV=den")
			s.waitFor("den", func(state appState) bool { return state.Connected })
			if c.then > 0 {
				s.settles("the first screen", sized.isATVs)
				s.call("testScreen", fmt.Sprint(c.then))
			}
			low := func(is sized) bool { return is.Height == c.want && is.Least == 680 && is.Most >= noLimit }
			s.settles("a TV's size on it", low)
			s.picks("kitchen")
			s.settles("a speaker's size", sized.fits)
			s.picks("den")
			s.settles("a TV's size again", low)
			s.quit()
		})
	}
}

// The controls stand closer together then, as in a window that somebody made as low: the touchpad needs the room.
func TestTheTouchpadKeepsItsRoomOnALowScreen(t *testing.T) {
	t.Parallel()
	pad := func(screen int, given string) float64 {
		s := newSized(t)
		s.screen(screen)
		s.write("status.json", speakerStatus("", "", true, "kitchen", "office"), 0600)
		s.start("remote", "RIMOKON_TV=den")
		s.waitFor("den", func(state appState) bool { return state.Connected })
		if given != "" {
			s.call("testGiven", given)
		}
		s.settles("680 high", func(is sized) bool { return is.Height == 680 })
		high := s.sees("remote", "the touchpad", func(l looked) bool { return l.Pad.Height > 0 }).Pad.Height
		s.quit()
		return high
	}
	if made, low := pad(1080, "680"), pad(720, ""); low != made {
		t.Errorf("680 high on a low screen, the touchpad has %v, and %v where somebody made the window that low", low, made)
	}
}

// The caster leaves room for a desktop's bar and its own title bar too.
func TestTheCasterFitsALowScreen(t *testing.T) {
	for screen, want := range map[int]string{1080: "1000 660", 720: "1000 624", 500: "1000 480"} {
		t.Run(fmt.Sprint(screen), func(t *testing.T) {
			t.Parallel()
			s := newSpeakerRemote(t)
			s.screen(screen)
			s.edit("shell.qml", "    function testHoldPad(): void {", `    function testCaster(): string { return casterLoader.item.width + " " + casterLoader.item.height }
    function testHoldPad(): void {`)
			s.start("cast")
			s.waitFor("the caster", func(state appState) bool { return slices.Contains(state.Windows, "cast") })
			if got, err := s.ipc("testCaster"); err != nil || got != want {
				t.Errorf("on a screen %d high the caster is %q (%v), want %q", screen, got, err, want)
			}
			s.quit()
		})
	}
}

// A TV's line in a broadcast that takes two lines has the room for both, whatever came into the window together with it.
// Qt 6.4 forgot that when a layout had looked at a new list before the window was drawn (plain/qs/Rimokon/Repeater.qml).
func TestALineOfABroadcastHasItsRoom(t *testing.T) {
	for _, lang := range []string{"en", "ar"} {
		t.Run(lang, func(t *testing.T) {
			t.Parallel()
			s := newControls(t, "LANGUAGE="+lang)
			words := appWords(t, lang)
			const wrong = "The TV doesn't answer. Check that it's on, and on the same network as this computer."
			s.says("cast", `{"state":"starting","title":"a","index":0,"position":0,"duration":0,"queue":[{"title":"a"}],"group":[`+
				`{"name":"living_room","kind":"lg","state":"error","message":"`+wrong+`"},{"name":"den","kind":"lg","state":"connecting"}]}`)
			two, one := "living room · "+words["cast.tv.error"].(string)+" · "+wrong, "den · "+words["cast.tv.connecting"].(string)
			s.sees("cast", "two lines for "+two, func(l looked) bool {
				return l.Places[one].Height > 0 && l.Places[two].Height > 1.5*l.Places[one].Height
			})
			s.quit()
		})
	}
}

// What comes into the open caster has a place of its own: a library, more TVs to play on, a broadcast. Qt 6.4 laid such a
// row on the next one, as it isn't done with all of a new window's layouts (plain/Quickshell/FloatingWindow.qml).
func TestWhatComesIntoTheCasterHasItsPlace(t *testing.T) {
	for _, library := range []bool{false, true} {
		t.Run(fmt.Sprintf("with a library %t", library), func(t *testing.T) {
			t.Parallel()
			s := newPerson(t, fakeStatus)
			s.edit("shell.qml", "    function testLeaveBox(", "    function testRefresh(): void { media.refresh() }\n    function testLeaveBox(")
			if library {
				s.rimokonIs(noLibraries, aLibrary)
			}
			s.at = "cast"
			s.opens()
			placed := func(what string, want func(looked) bool) {
				t.Helper()
				l := s.sees("cast", what, func(l looked) bool { return want(l) && slices.Contains(l.Buttons, "nas") == library })
				if on := l.covered(); len(on) > 0 {
					t.Errorf("with %s these lie on one another:\n%s", what, strings.Join(on, "\n"))
				}
			}
			placed("its videos", func(l looked) bool { return l.text("Holiday") })
			s.write("status.json", replaceOne(t, fakeStatus, `"host":"127.250.250.250"}]`, `"host":"127.250.250.250"},`+
				`{"id":"den","kind":"lg","host":"127.250.250.251","can_cast":true}]`), 0600)
			s.call("testRefresh")
			placed("a second TV", func(l looked) bool { return slices.Contains(l.Buttons, "den") })
			s.says("cast", `{"state":"playing","title":"Holiday","index":0,"position":5,"duration":60,"queue":[{"title":"Holiday"}],"group":[`+
				`{"name":"living_room","kind":"lg","state":"playing"},{"name":"den","kind":"lg","state":"connecting"}]}`)
			placed("a broadcast", func(l looked) bool { return l.text("den · connecting") })
			s.quit()
		})
	}
}
