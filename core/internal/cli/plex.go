package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/commandlist"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/exitcode"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/library"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	"github.com/eyadsibai/rimokon/core/internal/shared/plex"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// rimokon plex: a person's Plex account, and the servers that it reaches (shared/plex). One that they pick is a library
// like the others, whose key comes from the account (shared/library/account.go). What was being watched is in
// plex_resume.go, and the Plex apps of the TVs in plex_player.go.

const plexHelp = `= login: sign in to Plex with a code
  rimokon plex login             sign in to your Plex account: type the code that Rimokon shows
                                 at plex.tv/link, on any phone or computer
= servers: the Plex servers your account reaches
  rimokon plex servers [--json]  your servers, and those that others share with you
= use: cast from one of your Plex servers
  rimokon plex use SERVER [--name NAME]
                                 set a server up as a library to cast from
= continue: what you were watching on Plex
  rimokon plex continue [--json] what was begun and not finished, and the episodes that come
                                 next, with the place where each was stopped
= resume: go on with it on a TV
  rimokon plex resume [TV] [NUMBER|ID]
                                 play one of them there, at the second where it was stopped;
                                 without a number it shows the list and asks
= bind: tie the Plex app on a TV to it
  rimokon plex bind [TV] [NAME|ID]
                                 say which Plex app is on a TV, with Plex open there: rimokon
                                 move then has a film go on in it at the same second
= unbind: leave the Plex app on a TV alone
  rimokon plex unbind [TV]       take that back
= titles: show what Plex plays on a TV
  rimokon plex titles [TV] [on|off]
                                 have rimokon status, the bar and the phone page show the
                                 title and the place of what its Plex app plays; off until
                                 you turn it on
= logout: sign out of Plex
  rimokon plex logout            forget the sign-in, and what came with it: the libraries, and
                                 which Plex app is on which TV
`

func (b *rimokon) plex(args []string) int {
	cmd := ""
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	var do func(context.Context, []string) error
	switch cmd {
	case "", "-h", "--help", "help":
		fmt.Fprint(b.stdout, commandlist.Text(plexHelp))
		return 0
	case "login":
		do = b.plexLogin
	case "servers":
		do = b.plexServers
	case "use":
		do = b.plexUse
	case "continue":
		do = b.plexContinue
	case "bind":
		do = b.plexBind
	case "unbind":
		do = b.plexUnbind
	case "titles":
		do = b.plexTitles
	case "logout":
		do = b.plexLogout
	case "resume":
	default:
		return b.libraryEnd(exitcode.Wrong("unknown command %s (rimokon plex --help)", textfmt.Repr(cmd)))
	}
	if err := b.localSettings(); err != nil {
		return b.failed(err)
	}
	if cmd == "resume" {
		return b.plexResume(args)
	}
	return b.libraryEnd(b.untilStopped(context.Background(), func(ctx context.Context) error { return do(ctx, args) }))
}

// plexLogin signs in: with a code, so that no password is typed into Rimokon.
func (b *rimokon) plexLogin(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return exitcode.Wrong("usage: rimokon plex login")
	}
	in, err := plex.Begin(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(b.stdout, "On your phone or computer, open %s and type this code:\n\n    %s\n\n", plex.LinkPage, in.Code)
	fmt.Fprintf(b.stdout, "Waiting for you there; the code is good for %s. Ctrl-C stops.\n", minutes(time.Until(in.Until)))
	a, name, err := in.Wait(ctx)
	if ctx.Err() != nil {
		return errCancelled
	}
	if err != nil {
		return err
	}
	unlock, err := plex.Lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	if err = cmp.Or(ctx.Err(), a.Save()); err != nil {
		return err
	}
	as := ""
	if name != "" {
		as = " as " + name
	}
	fmt.Fprintf(b.stdout, "Signed in to Plex%s.\n", as)
	untied, err := plex.UnbindAll(a.Whose())
	b.plexUntied(untied)
	if err != nil {
		return err
	}
	unlock() // plex.tv may want the token changed for the next question, which needs the lock
	all, err := a.Servers(ctx)
	if err != nil {
		fmt.Fprintf(b.stderr, "%s: couldn't get the list of your servers (%v); try: rimokon plex servers\n", naming.New, err)
		return ctx.Err()
	}
	if err := b.plexRenew(ctx, a, all); err != nil {
		return err
	}
	switch len(all) {
	case 0:
		fmt.Fprintln(b.stdout, "Your account has no Plex server, and nobody shares one with it.")
		return nil
	case 1:
		if err := b.plexSetUp(ctx, a, all[0], ""); plex.SignedOut(err) {
			return err
		} else if err != nil {
			fmt.Fprintf(b.stderr, "%s: %v; you're signed in, so try again with: rimokon plex use %s\n", naming.New, err, all[0].Alias)
			b.logErr = library.LogText(err)
		}
		return ctx.Err()
	}
	fmt.Fprintln(b.stdout, "Your servers:")
	b.plexList(all)
	return nil
}

func minutes(d time.Duration) string {
	n := int(d.Round(time.Minute) / time.Minute)
	if n <= 1 {
		return "a minute"
	}
	return fmt.Sprintf("%d minutes", n)
}

// plexRenew gives the libraries that came with an earlier sign-in the keys of this one. Those whose server this account
// doesn't reach go: their keys were the other account's.
func (b *rimokon) plexRenew(ctx context.Context, a *plex.Account, all []plex.Server) error {
	unlock, err := library.LockMutation(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	if err := plexStill(a); err != nil {
		return err
	}
	libs, err := library.All()
	if err != nil {
		return err
	}
	var failed error
	for _, l := range libs {
		if l.Account() == "" {
			continue
		}
		if i := slices.IndexFunc(all, func(s plex.Server) bool { return s.ID == l.Server }); i >= 0 {
			failed = errors.Join(failed, l.Adopt(a, all[i]))
			continue
		}
		if err := l.DropWithAccount(); err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		fmt.Fprintf(b.stdout, "Removed the library %s: this account doesn't reach its server.\n", l.Name)
	}
	return failed
}

// plexStill is an error when the sign-in that a command began with isn't there any more, or is another one: what came with it
// went with it, so nothing may be saved for it now. The caller holds the lock of what it saves.
func plexStill(a *plex.Account) error {
	now, err := plex.Load()
	if err == nil && now.Client != a.Client {
		err = errors.New("somebody signed in to Plex again meanwhile; try again")
	}
	return err
}

// plexLibrary is the library that's on a server already, if any.
func plexLibrary(libs []library.Library, s plex.Server) (name string, ok bool) {
	for _, l := range libs {
		if l.Kind == "plex" && l.Server == s.ID {
			return l.Name, true
		}
	}
	return "", false
}

func (b *rimokon) plexServers(ctx context.Context, args []string) error {
	asJSON := len(args) == 1 && args[0] == "--json"
	if len(args) > 0 && !asJSON {
		return exitcode.Wrong("usage: rimokon plex servers [--json]")
	}
	a, err := plex.Load()
	if err != nil {
		return err
	}
	all, err := a.Servers(ctx)
	if err != nil {
		return err
	}
	if asJSON {
		rows := []any{}
		for _, s := range all {
			name, _ := plexLibrary(library.AllFrom(b.settings), s)
			rows = append(rows, jsonv.NewObject().Set("name", s.Alias).Set("title", s.Name).Set("owned", s.Owned).Set("owner", s.Owner).
				Set("online", !s.Away).Set("library", name))
		}
		fmt.Fprintln(b.stdout, jsonv.Dumps(rows, true))
		return nil
	}
	if len(all) == 0 {
		fmt.Fprintln(b.stdout, "your account has no Plex server, and nobody shares one with it")
		return nil
	}
	b.plexList(all)
	return nil
}

// plexList prints the servers, and how one is picked when none is yet.
func (b *rimokon) plexList(all []plex.Server) {
	libs, err := library.All()
	if err != nil {
		libs = library.AllFrom(b.settings)
	}
	used := false
	for _, s := range all {
		notes := []string{"yours"}
		if !s.Owned {
			notes[0] = "shared with you"
			if s.Owner != "" {
				notes[0] = "shared by " + s.Owner
			}
		}
		if s.Away {
			notes = append(notes, "off, or not connected to plex.tv")
		}
		if name, ok := plexLibrary(libs, s); ok {
			used = true
			notes = append(notes, "the library "+name)
		}
		fmt.Fprintf(b.stdout, "  %-20s %s  (%s)\n", s.Alias, s.Name, strings.Join(notes, ", "))
	}
	if !used {
		fmt.Fprintf(b.stdout, "Cast from one of them: rimokon plex use %s\n", all[0].Alias)
	}
}

func (b *rimokon) plexUse(ctx context.Context, args []string) error {
	want, name := "", ""
	for ; len(args) > 0; args = args[1:] {
		switch a := args[0]; {
		case a == "--name" && len(args) > 1:
			name, args = args[1], args[1:]
			if !config.IsName(name) {
				return exitcode.Wrong("a library's name is lowercase letters, digits and _, not %s", textfmt.Repr(name))
			}
		case strings.HasPrefix(a, "-") || want != "":
			return exitcode.Wrong("usage: rimokon plex use SERVER [--name NAME]   (see: rimokon plex servers)")
		default:
			want = a
		}
	}
	a, err := plex.Load()
	if err != nil {
		return err
	}
	all, err := a.Servers(ctx)
	if err != nil {
		return err
	}
	s, err := plex.Pick(all, want)
	if err != nil {
		return err
	}
	return b.plexSetUp(ctx, a, s, name)
}

// plexSetUp makes a server a library called name. With "" it's called as it was when it's one already, or after the server.
func (b *rimokon) plexSetUp(ctx context.Context, a *plex.Account, s plex.Server, name string) error {
	address, _, err := s.Reach(ctx)
	if err != nil {
		return err
	}
	unlock, err := library.LockMutation(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	if err := plexStill(a); err != nil {
		return err
	}
	if name == "" {
		libs, err := library.All()
		if err != nil {
			return err
		}
		var ok bool
		if name, ok = plexLibrary(libs, s); !ok {
			name = s.Alias
			for n := 2; slices.ContainsFunc(libs, func(l library.Library) bool { return l.Name == name }); n++ {
				name = fmt.Sprintf("%s_%d", s.Alias, n)
			}
		}
	}
	if err := config.LibraryEditable(name); err != nil {
		return err
	}
	l := library.FromPlex(name, a, s, address)
	called, err := l.Check(ctx, "")
	if err = cmp.Or(err, ctx.Err()); err != nil {
		return err
	}
	where, previous, err := l.SaveHeld(false)
	if err != nil {
		return err
	}
	fmt.Fprintf(b.stdout, "Added %s as the library %s (saved in %s). Try: rimokon library recent\n", called, name, where)
	if previous != nil && previous.SignOutIfUnusedHeld(context.WithoutCancel(ctx)) != nil {
		fmt.Fprintln(b.stderr, naming.New+": couldn't clean up the previous Jellyfin sign-in; check Dashboard > Devices")
	}
	return nil
}

// plexUntied says which TVs' Plex apps went with a sign-in.
func (b *rimokon) plexUntied(tvs []string) {
	if len(tvs) > 0 {
		fmt.Fprintf(b.stdout, "Rimokon leaves the Plex app alone now on: %s.\n", strings.Join(tvs, ", "))
	}
}

// plexLogout forgets the sign-in first, and then what came with it, as far as each can go.
func (b *rimokon) plexLogout(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return exitcode.Wrong("usage: rimokon plex logout")
	}
	unlock, err := plex.Lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	was, failed := plex.Forget()
	untied, err := plex.UnbindAll("")
	failed = errors.Join(failed, err)
	unlockLibraries, err := library.LockMutation(context.WithoutCancel(ctx))
	if err != nil {
		return errors.Join(failed, err)
	}
	defer unlockLibraries()
	libs, err := library.All()
	if err != nil {
		return errors.Join(failed, err)
	}
	var gone []string
	for _, l := range libs {
		if l.Account() == "" {
			continue
		}
		if err := l.DropWithAccount(); err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		gone = append(gone, l.Name)
	}
	if !was && len(gone)+len(untied) == 0 {
		if failed == nil {
			fmt.Fprintln(b.stdout, "Rimokon isn't signed in to Plex.")
		}
		return failed
	}
	fmt.Fprintln(b.stdout, "Signed out of Plex.")
	if len(gone) > 0 {
		fmt.Fprintf(b.stdout, "Removed what came with it: %s.\n", strings.Join(gone, ", "))
	}
	b.plexUntied(untied)
	fmt.Fprintln(b.stdout, "Your Plex account still lists Rimokon as a device. Remove it there too: app.plex.tv, Settings, Authorized Devices.")
	return failed
}
