package lg

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/installhint"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/pair"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
	"github.com/eyadsibai/rimokon/core/internal/shared/urlopen"
	"github.com/eyadsibai/rimokon/core/internal/shared/wol"
)

// What doesn't hold an SSAP connection: on (Wake-on-LAN), cast, devmode.

// sendWOL sends the TV the Wake-on-LAN packet: every wake in this driver goes through it.
func sendWOL(ctx context.Context, mac, host string) error { return wol.Send(ctx, mac, host) }

const wakeSent = "wake packet sent (needs TV setting: General > Devices > TV Management/Mobile TV On > Turn on via Wi-Fi)"

var errWakeOverride = device.Errorf(device.ErrCantDo, "Wake-on-LAN needs the TV's MAC address, which is only "+
	"saved for the configured TV (RIMOKON_LG_HOST points elsewhere)")

// wake sends the TV the Wake-on-LAN packet saved for it, and says so.
func (c tvConf) wake(ctx context.Context) (string, error) {
	if c.elsewhere() {
		return "", errWakeOverride
	}
	if route.Remote(c.host) { // with no MAC address too: none is ever learnt there
		return "", route.ErrWake
	}
	if c.mac == "" {
		const why = "no MAC address saved yet; run any rimokon command once while the TV is on"
		if c.name == "" && c.host == "" { // none is set up
			return "", device.Wrap(device.ErrCantDo, why, device.ErrNoTV)
		}
		return "", device.Errorf(device.ErrCantDo, why)
	}
	if err := sendWOL(ctx, c.mac, c.host); err != nil {
		return "", err
	}
	c.noteWake()
	return wakeSent, nil
}

// ---------- LG Developer Mode session renewal ----------
// Sideloaded apps like moonlight-tv live under LG Developer Mode, whose 1000-hour session
// expires unless ResetDevModeSession.dev is called with the TV's token now and then. That
// call goes to LG's servers, so the weekly timer renews it even when the TV is off.

// devmodeURL points to LG's session server. Tests redirect these calls to the simulator.
func devmodeURL() string {
	if u := os.Getenv("RIMOKON_LG_DEVMODE_URL"); u != "" {
		return strings.TrimRight(u, "/")
	}
	return "https://developer.lge.com"
}

func devmodeCheck() string { return devmodeURL() + "/secure/CheckDevModeSession.dev" }
func devmodeReset() string { return devmodeURL() + "/secure/ResetDevModeSession.dev" }

// devmodeFile is where this TV's Developer Mode token is kept (keys/<tv>.lg-devmode-token).
func (c tvConf) devmodeFile() string { return pair.Path("lg", c.name, "devmode-token") }

func (c tvConf) loadDevmodeToken() (string, error) {
	if tok := textfmt.Strip(os.Getenv("RIMOKON_LG_DEVMODE_TOKEN")); tok != "" {
		if !tokenRe.MatchString(tok) {
			return "", errors.New("RIMOKON_LG_DEVMODE_TOKEN doesn't look like an LG Developer Mode token; " +
				"unset RIMOKON_LG_DEVMODE_TOKEN or set it to the token")
		}
		return tok, nil
	}
	data, err := os.ReadFile(c.devmodeFile())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", errors.New(oserr(err, c.devmodeFile()))
	}
	tok := textfmt.Strip(string(data))
	if tok == "" {
		return "", nil
	}
	if !tokenRe.MatchString(tok) {
		return "", fmt.Errorf("%s doesn't look like an LG Developer Mode token; "+
			"run `rimokon tv devmode fetch` (after adding the TV in `rimokon tv devmode gui`) or `rimokon tv devmode set <token>`",
			c.devmodeFile())
	}
	return tok, nil
}

var tokenRe = lazy.Pattern(`^[A-Za-z0-9_-]{8,}$`)

var errDevmodeWords = errors.New("usage: rimokon tv devmode [renew [--quiet] | status | fetch | set <token> | gui | install moonlight]")

func (c tvConf) saveDevmodeToken(tok string) error {
	tok = textfmt.Strip(tok)
	if !tokenRe.MatchString(tok) {
		return errors.New("that doesn't look like an LG Developer Mode sessionToken")
	}
	kept, err := c.keep(c.devmodeFile(), "", func() error { return config.WritePrivate(c.devmodeFile(), []byte(tok+"\n")) })
	if err != nil {
		return errors.New(oserr(err, c.devmodeFile()))
	}
	if !kept {
		return errGone
	}
	return nil
}

// hideToken takes the token out of an error's text, as it is and as a link spells it:
// scrub already took the link out, but a server can echo the token back in its own words
// (a redirect to a malformed Location, say).
func hideToken(text, tok string) string {
	if tok == "" {
		return text
	}
	for _, t := range []string{tok, url.QueryEscape(tok), url.PathEscape(tok)} {
		text = strings.ReplaceAll(text, t, "...")
	}
	return text
}

// devmodeCall asks LG's server (u) about the session, and returns the time it has left.
func devmodeCall(u, tok string) (string, error) {
	text, err := urlopen.Text(u+"?"+urlopen.Form{"sessionToken", tok}.Encode(), nil, nil, 15*time.Second)
	var data *jsonv.Object
	if err == nil {
		var v any
		if v, err = jsonv.Load([]byte(text)); err == nil {
			if data = jsonv.AsObject(v); data == nil {
				err = errors.New("not a JSON object")
			}
		} else {
			err = fmt.Errorf("Expecting value: %v", err)
		}
	}
	if err != nil {
		return "", fmt.Errorf("couldn't reach developer.lge.com (%s)", hideToken(err.Error(), tok))
	}
	if data.Get("result") != "success" {
		why := data.Get("errorMsg")
		if !jsonv.Truthy(why) {
			why = data
		}
		return "", fmt.Errorf("LG refused the Developer Mode token (%s)", hideToken(jsonv.Str(why), tok))
	}
	if jsonv.Truthy(data.Get("errorMsg")) {
		return textfmt.Strip(jsonv.Str(data.Get("errorMsg"))), nil
	}
	return "", nil
}

// devmodeSSH uses the saved Developer Mode connection, for both fetching the token
// and installing a verified package. The key and askpass helper live only for this operation.
type devmodeSSH struct {
	host, port, user, key, temp string
	env                         []string
}

func (c tvConf) prepareDevmodeSSH(installing bool) (*devmodeSSH, error) {
	selected := c.host
	if host := override(); host != "" {
		if selected != "" && selected != host {
			if installing {
				return nil, errors.New("RIMOKON_LG_HOST points at a different TV than the configured LG TV; unset RIMOKON_LG_HOST or select the matching TV before installing Moonlight")
			}
			return nil, errors.New("RIMOKON_LG_HOST points at a different TV than the configured LG TV; " +
				"unset RIMOKON_LG_HOST or select the matching TV with `rimokon -t <tv> tv devmode fetch`")
		}
		selected = host
	}
	home := textfmt.PathStr(os.Getenv("HOME"))
	nova := filepath.Join(home, ".webos", "ose", "novacom-devices.json")
	dev, err := devManagerDevice(nova, selected)
	if err != nil {
		if installing {
			return nil, fmt.Errorf("authorize a Developer Mode SSH key and save the selected TV's SSH connection in %s (see docs/wireless-screen.md)", nova)
		}
		return nil, err
	}
	login, err := c.sshLogin(dev, home, nova)
	if err != nil {
		return nil, err
	}
	return login.prepare()
}

// devManagerDevice is webOS Dev Manager's entry in nova for the TV at selected, or its first
// one when no TV is.
func devManagerDevice(nova, selected string) (*jsonv.Object, error) {
	data, err := os.ReadFile(nova)
	var v any
	if err == nil {
		v, err = jsonv.Load(data)
	}
	if err != nil {
		return nil, fmt.Errorf("no webOS Dev Manager devices in %s; add the TV in `rimokon tv devmode gui` first, "+
			"or pass the token directly with `rimokon tv devmode set <token>`", nova)
	}
	devices, ok := v.([]any)
	if !ok || len(devices) == 0 {
		return nil, fmt.Errorf("%s has no devices", nova)
	}
	if selected == "" {
		if dev := jsonv.AsObject(devices[0]); dev != nil {
			return dev, nil
		}
		return nil, fmt.Errorf("%s has no devices", nova)
	}
	// SSH host names can be aliases. Require the saved address itself, without
	// resolving names or assuming different spellings refer to the same TV.
	for _, d := range devices {
		dev := jsonv.AsObject(d)
		if h, ok := dev.Get("host").(string); ok && h == selected {
			return dev, nil
		}
	}
	return nil, fmt.Errorf("no webOS Dev Manager device for %s in %s; "+
		"add the selected TV in `rimokon tv devmode gui` first, or pass its token directly with `rimokon tv devmode set <token>`",
		textfmt.Repr(selected), nova)
}

// devmodeLogin is how the TV's Developer Mode is reached over SSH. passphrase is its key's.
type devmodeLogin struct{ host, port, user, keyPath, passphrase string }

// sshLogin is the login that webOS Dev Manager's entry dev says, whose key must be there.
func (c tvConf) sshLogin(dev *jsonv.Object, home, nova string) (l devmodeLogin, err error) {
	said := func(name, otherwise string) string {
		if jsonv.Truthy(dev.Get(name)) {
			return jsonv.Str(dev.Get(name))
		}
		return otherwise
	}
	if l.host = said("host", ""); l.host == "" {
		if l.host, err = c.findHost(); err != nil {
			return l, err
		}
	}
	l.port, l.user, l.passphrase = said("port", "9922"), said("username", "prisoner"), said("passphrase", "")
	keyName := ""
	if pk := jsonv.AsObject(dev.Get("privateKey")); pk == nil {
		keyName = said("privateKey", "")
	} else if pk.Has("openSsh") {
		keyName = jsonv.Str(pk.Get("openSsh"))
	}
	if keyName == "" {
		name := any(l.host)
		if dev.Has("name") {
			name = dev.Get("name")
		}
		return l, fmt.Errorf("device %s in %s has no SSH privateKey", jsonv.Repr(name), nova)
	}
	l.keyPath = textfmt.PathStr(textfmt.ExpandUser(keyName))
	if !filepath.IsAbs(l.keyPath) {
		l.keyPath = filepath.Join(home, ".ssh", keyName)
	}
	if _, err := os.Stat(l.keyPath); err != nil {
		return l, fmt.Errorf("SSH key %s not found", l.keyPath)
	}
	return l, nil
}

// sshWait is how long ssh may take (tests shorten it).
var sshWait = 15 * time.Second

// prepare lends one private key copy to the token fetch or the install.
// The caller closes it after the last SSH command.
func (l devmodeLogin) prepare() (_ *devmodeSSH, resultErr error) {
	tmp, err := os.MkdirTemp("", "")
	if err != nil {
		return nil, err
	}
	defer func() {
		if resultErr != nil {
			os.RemoveAll(tmp)
		}
	}()
	// Copy the key with 0600 permissions in case webos-dev-manager left it readable to others
	tmpKey := filepath.Join(tmp, "id_tv")
	keyData, err := os.ReadFile(l.keyPath)
	if err == nil {
		err = os.WriteFile(tmpKey, keyData, 0o600)
	}
	if err != nil {
		return nil, errors.New(oserr(err, l.keyPath))
	}
	env, err := l.askpass(tmp)
	if err != nil {
		return nil, err
	}
	return &devmodeSSH{host: l.host, port: l.port, user: l.user, key: tmpKey, temp: tmp, env: env}, nil
}

func (l devmodeLogin) askpass(tmp string) ([]string, error) {
	env := os.Environ()
	if l.passphrase != "" {
		ask := filepath.Join(tmp, "askpass.sh")
		if err := os.WriteFile(ask, []byte("#!/bin/sh\nprintf '%s\\n' \"$RIMOKON_LG_SSH_PASS\"\n"), 0o700); err != nil {
			return nil, err
		}
		display := os.Getenv("DISPLAY")
		if display == "" {
			display = ":0"
		}
		env = append(env, "SSH_ASKPASS="+ask, "SSH_ASKPASS_REQUIRE=force", "RIMOKON_LG_SSH_PASS="+l.passphrase, "DISPLAY="+display)
	}
	return env, nil
}

func (s *devmodeSSH) close() { os.RemoveAll(s.temp) }

func (s *devmodeSSH) command(ctx context.Context, knownHosts, command string) *exec.Cmd {
	// webOS Developer Mode runs an older Dropbear SSH server with legacy ssh-rsa keys
	args := []string{"-p", s.port, "-i", s.key,
		"-o", "IdentitiesOnly=yes",
		// Older OpenSSH (8.x) refuses options it doesn't know
		"-o", "IgnoreUnknown=RequiredRSASize,PubkeyAcceptedAlgorithms,PubkeyAcceptedKeyTypes",
		"-o", "HostKeyAlgorithms=+ssh-rsa",
		"-o", "PubkeyAcceptedKeyTypes=+ssh-rsa",
		"-o", "PubkeyAcceptedAlgorithms=+ssh-rsa",
		"-o", "KexAlgorithms=+diffie-hellman-group14-sha1,diffie-hellman-group1-sha1",
		"-o", "RequiredRSASize=1024",
	}
	if knownHosts == "" {
		args = append(args, "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null")
	} else {
		args = append(args, "-F", "/dev/null", "-o", "StrictHostKeyChecking=accept-new",
			"-o", knownHostsOption(knownHosts), "-o", "GlobalKnownHostsFile=/dev/null",
			"-o", "ClearAllForwardings=yes", "-o", "ForwardAgent=no", "-o", "ForwardX11=no",
			"-o", "PreferredAuthentications=publickey", "-o", "IdentityAgent=none", "-o", "RequestTTY=no",
			"-o", "NumberOfPasswordPrompts=1")
	}
	args = append(args, "-o", "LogLevel=ERROR", "-o", "ConnectTimeout=8")
	cmd := exec.CommandContext(ctx, "ssh", append(args, s.user+"@"+s.host, command)...)
	cmd.Env = s.env
	if knownHosts != "" {
		cmd.Env = append(cmd.Env, "LC_ALL=C")
	}
	return cmd
}

func (c tvConf) fetchDevmodeToken() error {
	s, err := c.prepareDevmodeSSH(false)
	if err != nil {
		return err
	}
	defer s.close()
	tok, err := s.readToken()
	if err != nil {
		return err
	}
	return c.saveDevmodeToken(tok)
}

func (s *devmodeSSH) readToken() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), sshWait)
	defer cancel()
	cmd := s.command(ctx, "", "cat /var/luna/preferences/devmode_enabled")
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()
	var ee *exec.ExitError
	if runErr != nil && !errors.As(runErr, &ee) && ctx.Err() == nil {
		return "", fmt.Errorf("can't run ssh (%v)", runErr)
	}
	tok := textfmt.Strip(stdout.String())
	if runErr != nil || tok == "" {
		lines := textfmt.SplitLines(textfmt.Strip(stderr.String()))
		why := "SSH failed"
		if len(lines) > 0 {
			why = lines[len(lines)-1]
		}
		return "", fmt.Errorf("couldn't read token from the TV (%s); is it on with Developer Mode Key Server active?", why)
	}
	return tok, nil
}

// DevMode renews LG's 1000-hour Developer Mode session for sideloaded apps or opens webOS Dev Manager.
// Renewal uses LG's server. Fetch and install use the TV's SSH connection.
func (d *Driver) DevMode(ctx context.Context, args []string, out io.Writer) error {
	c := d.conf
	quiet := false
	var rest []string
	for _, a := range args {
		if a == "--quiet" {
			quiet = true
		} else {
			rest = append(rest, a)
		}
	}
	sub := "renew"
	if len(rest) > 0 {
		sub = rest[0]
	}
	if len(rest) > 1 && slices.Contains([]string{"renew", "status", "fetch", "gui"}, sub) {
		return errDevmodeWords
	}
	switch sub {
	case "install":
		if len(rest) != 2 || rest[1] != "moonlight" || quiet {
			return errors.New("usage: rimokon devmode install moonlight")
		}
		return c.installMoonlight(ctx, out)
	case "gui":
		exe := ""
		for _, b := range []string{"webos-dev-manager", "dev-manager-desktop"} {
			if p, err := exec.LookPath(b); err == nil {
				exe = p
				break
			}
		}
		if exe == "" {
			return errors.New("webos-dev-manager isn't installed. " + installhint.WebOSDevManager.Hint())
		}
		cmd := exec.Command(exe)
		cmd.Env = append(os.Environ(), "WEBKIT_DISABLE_DMABUF_RENDERER=1")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := cmd.Start(); err != nil {
			return err
		}
		cmd.Process.Release()
		return nil
	case "set":
		if len(rest) != 2 {
			return errors.New("usage: rimokon tv devmode set <sessionToken>")
		}
		if err := c.saveDevmodeToken(rest[1]); err != nil {
			return err
		}
		sub = "renew"
	case "fetch":
		if err := c.fetchDevmodeToken(); err != nil {
			return err
		}
		sub = "renew"
	}
	if sub != "renew" && sub != "status" {
		return errDevmodeWords
	}
	tok, err := c.loadDevmodeToken()
	if err != nil {
		return err
	}
	if tok == "" {
		if quiet {
			return nil
		}
		return errors.New("no Developer Mode token saved; run `rimokon tv devmode fetch` (after adding the TV in `rimokon tv devmode gui`) " +
			"or `rimokon tv devmode set <token>`")
	}
	if sub == "renew" {
		if _, err := devmodeCall(devmodeReset(), tok); err != nil {
			return err
		}
		left, err := devmodeCall(devmodeCheck(), tok)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "Developer Mode session renewed (%s remaining)\n", left)
		return nil
	}
	left, err := devmodeCall(devmodeCheck(), tok)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Developer Mode session: %s remaining\n", left)
	return nil
}
