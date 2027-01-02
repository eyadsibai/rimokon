package samsung

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/apps"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/netdial"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// unlistedFor is how long beam app remembers that a TV wouldn't list its apps (many 2020+
// models won't), so it isn't kept waiting for the list again.
const unlistedFor = 10 * time.Minute

// unlistedNote is where that's noted: one file per TV, by its address.
func (s *session) unlistedNote() string {
	return filepath.Join(config.StateDir(), "samsung-unlisted-"+addrSlug(s.d.now()))
}

// wontList says whether this TV said lately that it won't list its apps. A note from the
// future (the clock went back since) has expired: it can't say how old it is.
func (s *session) wontList() bool {
	st, err := os.Stat(s.unlistedNote())
	if err != nil {
		return false
	}
	age := time.Since(st.ModTime())
	return age >= 0 && age < unlistedFor
}

// appList is the TV's own list of apps, sorted by name, and whether it gave one. It
// notes the answer for wontList: a list forgets the note, a TV that didn't give one (but
// answered) sets it; a connection that failed (err) changes nothing.
func (s *session) appList(ctx context.Context) (list []device.App, listed bool, err error) {
	list, listed, err = s.installedApps(ctx)
	note := s.unlistedNote()
	switch {
	case listed:
		os.Remove(note)
	case err == nil:
		if os.MkdirAll(filepath.Dir(note), 0o700) == nil {
			if f, err := os.OpenFile(note, os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
				f.Close()
				now := time.Now()
				os.Chtimes(note, now, now)
			}
		}
	}
	if !listed {
		return nil, false, err
	}
	sort.SliceStable(list, func(i, j int) bool { return textfmt.Lower(list[i].Name) < textfmt.Lower(list[j].Name) })
	return list, true, nil
}

// Apps is the TV's own list of apps. One that answers and won't give it can't list its apps: what
// FallbackApps gives is a guess, not what's installed.
func (s *session) Apps(ctx context.Context) ([]device.App, error) {
	h, err := s.d.where(ctx)
	if err != nil { // no TV set up: nothing to guess for
		return nil, err
	}
	if s.d.inSDB() {
		return sdbApps(ctx, h)
	}
	list, listed, err := s.appList(ctx)
	if err != nil {
		return nil, s.didnt("list its apps", err)
	}
	if !listed {
		return nil, device.Unsupported("list its apps")
	}
	return list, nil
}

// FallbackApps are the apps Rimokon knows Samsung IDs for, each ID in turn (device.FallbackApps).
func (s *session) FallbackApps(err error) ([]device.App, bool) {
	var re *remoteErr
	if !errors.Is(err, device.ErrUnsupported) && !errors.As(err, &re) && !stayedHere(err) {
		return nil, false
	}
	var out []device.App
	for _, a := range apps.Known("samsung") {
		for _, id := range a.Samsung {
			out = append(out, device.App{ID: id, Name: a.Label})
		}
	}
	return out, true
}

// wakeAnswerWait is how long a TV that answered nothing before its wake packet gets to
// answer at all, before beam app gives up on it: it may be in deep standby, or there may be no
// TV there (a wrong address, a network that's down). One that answered gets wakeWait to come on.
var wakeAnswerWait, wakeWait = 20 * time.Second, time.Minute

// PrepareAppLaunch wakes the TV before looking up the app. After Wake-on-LAN,
// wait for both its power state and the port that serves its app API.
//
// A TV that answers nothing, with no MAC saved to wake it by, isn't woken: the launch then says
// it can't reach it, as it did before beam app woke a TV, rather than that a MAC is missing.
func (d *Driver) PrepareAppLaunch(ctx context.Context, say func(string)) error {
	h, err := d.where(ctx)
	if err != nil {
		return err
	}
	in, answered := d.deviceInfo(ctx, h, 2*time.Second)
	// Silent, this launch only: said by Launch, in its words, before anything waits on the TV
	silent := !answered && (len(d.wakeAt()) == 0 || d.elsewhere())
	d.setSilent(silent)
	if answered && (!in.described || poweredOn(in.dev)) {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if silent {
		return nil
	}
	if err := d.sendWake(ctx, h); err != nil {
		return err
	}
	say("the TV is off: turning it on")
	wait, cancel := context.WithTimeout(ctx, wakeWait)
	defer cancel()
	answerBy := time.Now().Add(wakeAnswerWait)
	poll := time.NewTicker(500 * time.Millisecond)
	defer poll.Stop()
	for {
		in, ok := d.deviceInfo(wait, h, 2*time.Second)
		answered = answered || ok
		if ok && in.described && poweredOn(in.dev) {
			dial := netdial.Dialer{Timeout: time.Second}
			if conn, err := dial.DialContext(wait, "tcp", net.JoinHostPort(h, d.tlsPort)); err == nil {
				conn.Close()
				return nil
			}
		}
		if !answered && time.Now().After(answerBy) {
			return device.Errorf(device.ErrUnreachable, fmt.Sprintf("the TV at %s didn't answer, even after Wake-on-LAN; "+
				"check its address, and that it's on the network", h))
		}
		select {
		case <-poll.C:
		case <-wait.Done():
			if err := ctx.Err(); err != nil {
				return err
			}
			return device.Errorf(device.ErrCantDo, "the TV didn't turn on; check Power On with Mobile in the TV's settings")
		}
	}
}

// setSilent and isSilent are the driver's silent flag.
func (d *Driver) setSilent(on bool) {
	var v int32
	if on {
		v = 1
	}
	atomic.StoreInt32(&d.silent, v)
}

func (d *Driver) isSilent() bool { return atomic.LoadInt32(&d.silent) == 1 }

// Resolve finds the app the words name (device.AppResolver). Beam's own IDs for it first,
// asked of the TV over REST (quick, and no list to wait for); then the lists there are
// (listedApp); else the first of Beam's IDs, or the words as an ID (the TV's 404 then says
// it hasn't it).
// Nothing is asked of a TV that PrepareAppLaunch found silent: Launch says it's unreachable.
func (s *session) Resolve(ctx context.Context, words []string) (device.App, error) {
	q := strings.Join(words, " ")
	known := apps.Find(q)
	s.asked, s.missing = q, ""
	if known != nil {
		s.asked = known.Label
	}
	h, err := s.d.where(ctx)
	if err != nil {
		return device.App{}, err
	}
	var ids []string
	if known != nil {
		for _, id := range known.Samsung {
			if id == q { // one of its IDs, asked for by itself: that one
				return device.App{ID: q, Name: known.Label}, nil
			}
		}
		ids = known.Samsung
	}
	if !s.d.isSilent() { // nothing answers there: each request would only wait out its timeout
		for _, id := range ids {
			if s.d.installed(ctx, h, id) {
				return device.App{ID: id, Name: known.Label}, nil
			}
		}
		if a, ok := s.listedApp(ctx, h, q); ok {
			return a, nil
		}
	}
	if len(ids) > 0 {
		return device.App{ID: ids[0], Name: known.Label}, nil
	}
	return device.App{ID: q, Name: q}, nil
}

// listedApp looks for an app in sdb's list, on a TV that's set up for it, as rimokon apps --all does. Else, and when
// sdb can't say, it looks in the TV's own, unless the TV said lately that it won't give one.
func (s *session) listedApp(ctx context.Context, h, q string) (device.App, bool) {
	var noList error
	if s.d.inSDB() {
		list, err := sdbApps(ctx, h)
		if a, ok := listMatch(q, list); ok {
			s.missing = "sdb lists " + a.Name + ", but the TV says that it doesn't have it; open it with the TV's own remote"
			return a, true
		}
		noList = err
	}
	if !s.wontList() {
		list, _, _ := s.appList(ctx) // one that gives none is asked for the app itself
		if a, ok := listMatch(q, list); ok {
			return a, true
		}
	}
	if noList != nil {
		s.missing = "can't find " + s.asked + " on the TV: " + noList.Error()
	}
	return device.App{}, false
}

// listMatch is the app that list has for q: an exact id or name, else the first with q in
// its name or id (any case).
func listMatch(q string, list []device.App) (device.App, bool) {
	low := textfmt.Lower(q)
	for _, a := range list {
		if textfmt.Lower(a.ID) == low || textfmt.Lower(a.Name) == low {
			return a, true
		}
	}
	for _, a := range list {
		if strings.Contains(textfmt.Lower(a.Name), low) || strings.Contains(textfmt.Lower(a.ID), low) {
			return a, true
		}
	}
	return device.App{}, false
}

// NoLaunchParams: Samsung's launch takes none (device.NoLaunchParams).
func (s *session) NoLaunchParams() {}

// Launch opens an app over REST. One the TV hasn't is its 404: "the TV doesn't have <name>". It gives the app nothing to
// open: a video for YouTube and a page for the browser go over the remote's connection (launch.go).
func (s *session) Launch(ctx context.Context, a device.App, params device.Params) error {
	if len(params) > 0 {
		return device.Unsupported("open an app with --params")
	}
	h, err := s.d.where(ctx)
	if err != nil {
		return err
	}
	asked := s.asked
	if asked == "" {
		asked = a.Name
	}
	if s.d.isSilent() { // as a request to it would have said, once its timeouts ran out
		return device.Wrap(device.ErrUnreachable, "couldn't launch "+asked+": "+restUnreachable, errors.New(restUnreachable))
	}
	hasnt := device.Errorf(device.ErrRefused, cmp.Or(s.missing, "the TV doesn't have "+a.Name))
	if !mayBeID(a.ID) {
		return hasnt
	}
	v, err := s.d.appRequest(ctx, http.MethodPost, h, a.ID)
	if err != nil {
		return device.Wrap(device.ErrUnreachable, "couldn't launch "+asked+": "+err.Error(), err)
	}
	if notFound(v) {
		return hasnt
	}
	return nil
}

// mayBeID says whether these words can be an app's ID, which goes into the address that the TV is asked
// at: what somebody typed may be anything.
func mayBeID(id string) bool {
	return id != "" && id != "." && id != ".." && strings.IndexFunc(id, func(c rune) bool {
		return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("._-", c))
	}) < 0
}
