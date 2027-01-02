// Package lg controls LG webOS TVs. SSAP on port 3001 handles pairing and app requests. The pointer
// socket carries key presses. Wake-on-LAN wakes a sleeping TV.
package lg

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/apps"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

const homeApp = "com.webos.app.home"

// media maps playback commands to webOS names.
var media = map[string]string{"play": "play", "pause": "pause", "stop": "stop", "ff": "fastForward", "rew": "rewind"}

// strOr formats a field as text. A missing field gives def.
func strOr(d *jsonv.Object, key, def string) string {
	if d.Has(key) {
		return jsonv.Str(d.Get(key))
	}
	return def
}

// setScreen switches the panel off or on while audio keeps playing. The URI depends on the webOS
// version.
func setScreen(tv *TV, on bool) error {
	verb := "turnOffScreen"
	if on {
		verb = "turnOnScreen"
	}
	_, err := tv.callAny([]string{"ssap://com.webos.service.tvpower/power/" + verb,
		"ssap://com.webos.service.tv.power/" + verb}, map[string]any{"standbyMode": "active"})
	return err
}

// inputConnected: something is plugged into this input. `connected` follows the signal,
// not the cable: a real LG reports the input you're watching as connected: false with
// hdmiPlugIn: true (#92).
func inputConnected(d *jsonv.Object) bool {
	return jsonv.Truthy(d.Get("connected")) || jsonv.Truthy(d.Get("hdmiPlugIn"))
}

type app struct{ id, title string }

func listApps(ctx context.Context, tv *TV) ([]app, error) {
	p, err := tv.callWithin(ctx, "ssap://com.webos.applicationManager/listLaunchPoints", nil, 15*time.Second)
	if err != nil {
		return nil, err
	}
	var apps []app
	if list, ok := p.Get("launchPoints").([]any); ok {
		for _, lp := range list {
			o := jsonv.AsObject(lp)
			apps = append(apps, app{jsonv.Str(o.Get("id")), textfmt.Printable(strOr(o, "title", ""))})
		}
	}
	sort.SliceStable(apps, func(i, j int) bool { return textfmt.Lower(apps[i].title) < textfmt.Lower(apps[j].title) })
	return apps, nil
}

// Apps the TV opens but leaves out of its launch points, by the name it shows
var systemTitles = map[string]string{"com.webos.app.livetv": "Live TV", homeApp: "Home", apps.SoundShare: "Sound Share"}

var hdmiApp = lazy.Pattern(`^com\.webos\.app\.hdmi(\d+)$`)

// appLabel is how to name an app or input to the user: its title, or HDMI N.
func appLabel(id string, apps []app) string {
	if m := hdmiApp.FindStringSubmatch(id); m != nil {
		return "HDMI " + m[1]
	}
	for i := len(apps) - 1; i >= 0; i-- { // The last entry for an ID wins.
		if apps[i].id == id {
			if apps[i].title != "" {
				return apps[i].title
			}
			break
		}
	}
	if t := systemTitles[id]; t != "" {
		return t
	}
	return id
}

func foregroundApp(tv *TV) (string, error) {
	p, err := tv.call("ssap://com.webos.applicationManager/getForegroundAppInfo", nil)
	if err != nil {
		return "", err
	}
	if p.Has("appId") {
		return jsonv.Str(p.Get("appId")), nil
	}
	return "", nil
}

// foregroundOrBlank is the app on screen, or "" when the TV won't say, or doesn't answer
// within wait: commands ask it on the side, and mustn't stall or fail over it.
func foregroundOrBlank(tv *TV, wait time.Duration) (string, error) {
	p, err := tv.callWait("ssap://com.webos.applicationManager/getForegroundAppInfo", nil, wait)
	var te tvError
	if errors.As(err, &te) || errors.Is(err, errNoAnswer) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if p.Has("appId") {
		return jsonv.Str(p.Get("appId")), nil
	}
	return "", nil
}

// closeApp tries SSAP first. If the TV refuses to close an app launched by DIAL, ask DIAL to stop it
// (#147). Keep the original error if both fail.
func closeApp(tv *TV, id string) error {
	_, err := tv.call("ssap://system.launcher/close", map[string]any{"id": id})
	var te tvError
	name, dial := dialApps[id]
	if err == nil || !dial || !errors.As(err, &te) || !strings.HasPrefix(te.text, "403") {
		return err
	}
	if dialStop(context.Background(), tv.host, name, 5*time.Second) != nil {
		return err
	}
	return nil
}

// keyboardFocus is the TV keyboard's focus in a registerRemoteKeyboard message, and
// whether the message says.
func keyboardFocus(msg message, id string) (focus, ok bool) {
	if msg.Get("id") != id {
		return false, false
	}
	w := jsonv.AsObject(payloadOf(msg).Get("currentWidget"))
	if w == nil || !w.Has("focus") {
		return false, false
	}
	return jsonv.Truthy(w.Get("focus")), true
}

// keyboardAnswer is how long the TV has to say whether its keyboard is open.
const keyboardAnswer = 800 * time.Millisecond

// tvKeyboardOpen says whether the webOS system keyboard has focus right now.
func tvKeyboardOpen(tv *TV) (bool, error) {
	if err := tv.subscribe("kbdcheck", "ssap://com.webos.service.ime/registerRemoteKeyboard"); err != nil {
		return false, errLost{err}
	}
	deadline := time.Now().Add(route.Wait(tv.host, keyboardAnswer))
	for {
		left := time.Until(deadline)
		if left <= 0 {
			return false, nil
		}
		msg, _ := tv.next(left)
		if msg == nil {
			return false, nil
		}
		if focus, ok := keyboardFocus(msg, "kbdcheck"); ok {
			return focus, nil
		}
	}
}

// tvCaller is tv.call as the screenshots and grid typing take it.
func tvCaller(tv *TV) caller {
	return func(uri string) (*jsonv.Object, error) { return tv.call(uri, nil) }
}
