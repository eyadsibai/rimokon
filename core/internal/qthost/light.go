package qthost

import (
	"context"
	"fmt"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dbus"
)

// Whether the desktop is set to light is asked of its portal here, for a Qt that doesn't know: Ubuntu 24.04's never
// does, and Debian 13's doesn't on GNOME. The windows read it as a variable of this name (apps/linux/Rimokon/Style.qml).
const lightName = "RIMOKON_DESKTOP_LIGHT"

const (
	portal     = "org.freedesktop.portal.Desktop"
	portalPath = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	settings   = "org.freedesktop.portal.Settings"
	appearance = "org.freedesktop.appearance"
	scheme     = "color-scheme"
	light      = uint32(2) // 1 is dark, 0 no preference
)

// portalWait is how long the windows wait for the portal's first answer, which mostly comes long before Qt is ready.
const portalWait = time.Second

// followLight tells whether the desktop is set to light: once within portalWait, and then at each change until ctx is
// done. Without a portal it isn't.
func followLight(ctx context.Context) <-chan bool {
	heard, told := make(chan bool), make(chan bool)
	go hearLight(ctx, func(is bool) {
		select {
		case heard <- is:
		case <-ctx.Done():
		}
	})
	go func() {
		defer close(told)
		is := false
		select {
		case is = <-heard:
		case <-time.After(portalWait):
		case <-ctx.Done():
			return
		}
		for news := told; ; {
			select {
			case news <- is:
				news = nil
			case next := <-heard:
				if next != is {
					is, news = next, told
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	return told
}

// hearLight asks the portal, and says its answer and each change, until ctx is done or the bus has gone.
func hearLight(ctx context.Context, say func(is bool)) {
	conn, err := dbus.Session()
	if err != nil {
		say(false)
		return
	}
	defer conn.Close()
	hear := func(value any) {
		if now, ok := number(value); ok {
			say(now == light)
		}
	}
	conn.Handle(func(m *dbus.Message) {
		if m.Type == dbus.TypeSignal && m.Member == "SettingChanged" && len(m.Body) == 3 && m.Body[0] == appearance && m.Body[1] == scheme {
			hear(m.Body[2])
		}
	})
	// The changes first, so that none falls between the two
	if err := conn.AddMatch(ctx, fmt.Sprintf("type='signal',interface='%s',member='SettingChanged',arg0='%s'", settings, appearance)); err != nil {
		return
	}
	if body, err := conn.Call(ctx, portal, portalPath, settings, "Read", "ss", appearance, scheme); err != nil || len(body) != 1 {
		say(false) // no portal, or one that doesn't know this. It may still come, and then say a change
	} else {
		hear(body[0])
	}
	select {
	case <-ctx.Done():
	case <-conn.Done():
	}
}

// number is a setting's value, out of the variants it comes in: the portal's old call wraps it twice.
func number(v any) (uint32, bool) {
	for {
		inner, ok := v.(dbus.Variant)
		if !ok {
			n, ok := v.(uint32)
			return n, ok
		}
		v = inner.Value
	}
}

func withLight(env map[string]string, is bool) map[string]string {
	env[lightName] = map[bool]string{true: "1", false: "0"}[is]
	return env
}
