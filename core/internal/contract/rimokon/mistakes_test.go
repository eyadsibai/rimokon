package rimokon

import (
	"runtime"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// mistakes are commands with a word too many, one that's missing, or one that can't be: each ends with 2 and says so
// before a TV or speaker is asked anything or something starts. So "rimokon off --at 23:00" doesn't turn the TV off at
// once. (The addresses answer nothing: one that was asked would be said to be off, with 1.)
const mistakes = `
pleh
-t
-t nobody vol 5
-t nobody on
-s
-s nobody vol 5
status now
status --xml
status --json now
vol 150
vol banana
vol up down
volume 101
mute now
unmute now
on please
on --in 5m
off now
off --at 23:00
off --in
off --in banana
off --in 5m now
tv off now
tv off --in 0
tv off --in 99999h
tv off --cancel now
tv pleh
tv vol 150
tv mute now
tv status now
tv host now
tv foreground now
tv apps now
tv sound banana
tv screen pleh
tv screen off now
input --json now
input --id
input --exact
app --params
app netflix --params {
app netflix --params banana
close
close --home
key
key --hold 2
key --hold banana HOME
key HOME --hold 2s
notify
notify --icon
notify --stdin text
alert
alert --for
alert --for banana hi
alert --wake --stdin text
message
message --for banana hi
message --seconds banana hi
message --save
message --size banana hi
message --color banana hi
play now
pause now
stop now
ff now
rew now
tv next now
type
gridtype
voice now
tv voice --banana
open
open banana fish
pair now please
remote now
remote --banana
pipe now
pipe --banana
shot a b
shot --banana
peek banana
peek 1 2
youtube
youtube banana fish
youtube https://example.com/
youtube search
youtube search --limit 5 cats
tv youtube
tv ytsearch
seek
seek banana
seek 1 2
cast
cast play
cast next now
cast prev now
cast pause now
cast resume now
cast toggle now
cast restart now
cast stop now
cast clear now
cast quit now
cast resync banana
cast status --xml
cast seek
cast seek banana
cast jump
cast jump banana
cast remove
cast remove banana
cast move 1
cast move 1 banana
cast sub-offset
cast sub-offset banana
cast history banana
cast history --limit banana
cast recent banana
cast --to
cast --all --to lg film.mp4
cast --banana film.mp4
cast play --banana film.mp4
cast play --start banana film.mp4
cast play --at 5
cast play --at banana film.mp4
cast play --at -5 film.mp4
cast --at
cast --at banana film.mp4
cast --library
videos now
library pleh
library add
library add jellyfin
library add banana http://127.0.0.9
library add plex banana
library remove
library remove nobody
library search
library recent --banana
library recent --limit banana
library recent --library nobody
library continue now
library continue --banana
library continue --limit banana
library continue --library nobody
library browse --library nobody
library list all
library discover now
plex pleh
plex login now
plex servers now
plex servers --banana
plex use a b
plex use attic --name
plex use attic --name My-Films
plex continue now
plex continue --banana
plex resume lg
plex resume nobody 1
plex resume lg 1 2
plex resume lg 1 --banana
plex bind nobody
plex bind lg a b
plex bind --banana
plex unbind nobody
plex unbind lg now
plex titles nobody on
plex titles lg maybe
plex logout now
apps fish
apps --banana
apps --all --banana
tvs --banana
speakers --banana
use
use nobody
use a b
link
link nobody
link den nobody
link den to nobody
unlink
forget
forget nobody
rename
rename nobody x
rename lg
log --banana
logs banana
log --bundle a b
discover now
discover --banana
doctor now
doctor --banana
setup --banana
setup 127.0.0.8 127.0.0.9
firewall banana
firewall --banana
wait-tv banana
wait-tv 1 2
devmode pleh
devmode set
devmode renew --banana
devmode status now
devmode fetch now
devmode gui now
scenes now
show
show nobody
show a b
schedule
schedule pleh
schedule add
schedule add weekdays
schedule add weekdays 25:00 off
schedule add banana 23:00 off
schedule add weekdays 23:00 --zone Mars/Base off
schedule add weekdays 23:00
schedule remove
schedule remove nobody
schedule disable nobody
schedule list --xml
activity
activity pleh
activity start nobody
activity stop now
activity forget
palette now
palette --banana
palette --run
web now
web --banana
web --port
web --port banana
web --port 99999
web guest --banana
web guest --for
web guest --for banana
web guest revoke nobody
menu pleh
menu install now
settings pleh
settings move now
help pleh
help a b
version now
mqtt pleh
mqtt --banana
mcp now
mcp --banana
screen pleh
screen on --mode
screen on --mode banana;fish
screen on --pos a/b
screen on --banana
screen audio loud
screen off now
screen status --xml
screen setup now
screen pair 1234
screen mirror --banana
screen extend --banana
headless banana
headless --banana
present
present --banana x
present next now
present goto
test-screen banana
test-screen --banana
move
move nobody
move to nobody
move lg nobody
speaker
speaker pleh
sound-mode banana fish
picture-mode --list movie
sound-mode --list stereo
speaker mode game
-s den sound-mode banana fish
speaker power on
speaker group
speaker join den
speaker leave
-s den speaker power on
-s hall speaker input TV
-s avr speaker input banana
-s den speaker group hall
-s den speaker join
-s den speaker join hall avr
-s den speaker join nobody
-s den speaker join den
-s den speaker join hall
-s den speaker leave now
-s avr speaker group
-s avr speaker join den
-s avr speaker leave
-s den mute now
-s den vol banana
-s den vol up down
-s hall vol 150
-s avr vol banana
-s avr vol +90
sonos
sonos pleh
-s den sonos volume banana
-s den sonos volume 150
-s den sonos relative_volume x
-s den sonos play now
-s hall sonos play
receiver
adapters now
-t stick off now
-t stick input 3
-t stick key HOME
-t sam notify hi
-t sam gridtype hi
-t sam shot
-t sam vol 150
-t sam type
-t droid app
-t droid key BANANA
-t droid input banana
-t droid vol 150
-t droid open
-t ro key BANANA
-t ro type
-t wall vol 150
-t wall key HOME
-t wall app netflix
`

const mistakenHome = `default = "lg"
[tv.lg]
kind = "lg"
host = "127.250.250.10"
[tv.sam]
kind = "samsung"
host = "127.250.250.11"
[tv.droid]
kind = "androidtv"
host = "127.250.250.12"
[tv.stick]
kind = "chromecast"
host = "127.250.250.13"
[tv.ro]
kind = "roku"
host = "127.250.250.14"
[tv.wall]
kind = "dlna"
host = "127.250.250.15"
[speaker.den]
kind = "sonos"
host = "127.250.250.20"
[speaker.hall]
kind = "heos"
host = "127.250.250.21"
[speaker.avr]
kind = "denon-avr"
host = "127.250.250.22"
[library.films]
kind = "plex"
url = "http://127.250.250.30:32400"
`

func TestAMistakeInACommandEndsWithTwoAndDoesNothing(t *testing.T) {
	t.Parallel()
	lines := strings.Split(strings.TrimSpace(mistakes), "\n")
	const homes = 4
	for n := range homes {
		t.Run("", func(t *testing.T) {
			t.Parallel()
			h := contract.New(t)
			h.ConfigTOML(mistakenHome)
			for i := n; i < len(lines); i += homes {
				args, code := strings.Fields(lines[i]), 2
				if runtime.GOOS != "linux" && (args[0] == "screen" || args[0] == "headless") {
					code = 1 // it needs Linux, and its words aren't looked at
				}
				r := h.Rimokon(args...)
				if r.Code != code || r.Out != "" || r.Err == "" {
					t.Errorf("rimokon %s: exit %d, stdout %q, stderr %q; want exit %d, and only why", lines[i], r.Code, r.Out, r.Err, code)
				}
			}
		})
	}
}
