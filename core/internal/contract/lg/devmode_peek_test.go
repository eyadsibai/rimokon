//go:build linux || darwin

package lg

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

const (
	peeking = "rimokon: watching the TV; close the window or press Ctrl+C to stop\n"
	black   = "rimokon: the screenshot is black: the TV hides protected video (Netflix, Prime Video, live TV, HDMI inputs) from screenshots\n"
)

func TestPeek_ReadsTheIntervalAsPythonDoes(t *testing.T) {
	h := newTV(t)
	h.Install("mpv")

	// float() takes any script's digits, and NaN with a sign: max(0.3, nan) is 0.3.
	t.Run("Valid", func(t *testing.T) {
		h.sim.Set(to{"screenshot": []int{0, 0, 0}})
		for _, arg := range []string{"٠.٣", "-nan", "+NaN"} {
			h.Rimokon("peek", arg).Want(0, "", peeking+black)
		}
	})

	// ASCII separators \x1c-\x1f are not float() whitespace.
	t.Run("ControlSeparators", func(t *testing.T) {
		for _, arg := range []string{"\x1c1", "\x1f1"} {
			h.Rimokon("peek", arg).Want(2, "", "rimokon: usage: rimokon tv peek [seconds between frames]\n")
		}
	})
}

func TestDevMode_ARefusalNeverSaysTheToken(t *testing.T) {
	h := newTV(t)
	const token = "abcdEFGH1234_-"
	h.sim.Set(to{"devmode_token": token, "devmode_echo": true})
	h.with("RIMOKON_LG_DEVMODE_URL=http://"+h.host+":1817", "RIMOKON_LG_DEVMODE_TOKEN=otherToken123").
		Rimokon("devmode", "status").
		Want(1, "", "rimokon: LG refused the Developer Mode token (Invalid session token ... (sessionToken=...))\n")
}

func TestDevMode_BadTokensAndUsage(t *testing.T) {
	h := newTV(t)
	url := "RIMOKON_LG_DEVMODE_URL=http://" + h.host + ":1817"
	tokenPath := h.Path("config/rimokon/keys/living.lg-devmode-token")

	t.Run("SetAndUsage", func(t *testing.T) {
		for _, tok := range []string{"short", "has space in it", "semi;colon;s"} {
			h.Rimokon("devmode", "set", tok).Want(1, "", "rimokon: that doesn't look like an LG Developer Mode sessionToken\n")
		}
		for _, args := range [][]string{{"devmode", "set"}, {"devmode", "set", strings.Repeat("a", 10), strings.Repeat("b", 10)}} {
			h.Rimokon(args...).Want(2, "", "rimokon: usage: rimokon tv devmode set <sessionToken>\n")
		}
		h.Rimokon("devmode", "frob").Want(2, "", "rimokon: usage: rimokon tv devmode [renew [--quiet] | status | fetch | set <token> | gui | install moonlight]\n")
		// devmode gui without webos-dev-manager: install_test.go, with its install hint
		if _, err := os.Stat(tokenPath); !os.IsNotExist(err) {
			t.Errorf("token file exists after bad set/usage: err=%v", err)
		}
	})

	t.Run("EnvAndFileTokens", func(t *testing.T) {
		for _, tok := range []string{"short", "other Tok+en/1&2", `bad\tok/123`, "toké123456"} {
			h.with(url, "RIMOKON_LG_DEVMODE_TOKEN="+tok).Rimokon("devmode", "status").
				Want(1, "", "rimokon: RIMOKON_LG_DEVMODE_TOKEN doesn't look like an LG Developer Mode token; "+
					"unset RIMOKON_LG_DEVMODE_TOKEN or set it to the token\n")
		}
		h.File("config/rimokon/keys/living.lg-devmode-token", "bad\\tok/123\n", 0o600)
		h.with(url).Rimokon("devmode", "status").
			Want(1, "", fmt.Sprintf("rimokon: %s doesn't look like an LG Developer Mode token; "+
				"run `rimokon tv devmode fetch` (after adding the TV in `rimokon tv devmode gui`) "+
				"or `rimokon tv devmode set <token>`\n", tokenPath))
		must(t, os.Remove(tokenPath))
		if _, err := os.Stat(tokenPath); !os.IsNotExist(err) {
			t.Errorf("token file still exists: err=%v", err)
		}
	})
}
