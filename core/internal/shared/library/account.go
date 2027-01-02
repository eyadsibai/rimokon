package library

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"os"
	"slices"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	plextv "github.com/eyadsibai/rimokon/core/internal/shared/plex"
)

// A Plex server that came with the account at plex.tv has its address and its token from there. Both can change: the
// server gets another address at home, this computer is somewhere else, or the account takes Rimokon off and on again.
// plex.tv then says what they are now. The settings keep the address that it had when it was set up. The one that it has
// now is beside its token.

// elsewhere is how long an address from outside the home is used: after that the one in the settings is tried first again,
// as the computer may be back.
const elsewhere = time.Hour

// foundAt is where plex.tv last had the server, "" for where the settings have it.
func foundAt(record *jsonv.Object) string {
	at, ok := plextv.MaySend(text(record.Get("at")))
	if !ok {
		return ""
	}
	if until := text(record.Get("until")); until != "" {
		if t, err := time.Parse(time.RFC3339, until); err != nil || time.Until(t) <= 0 || time.Until(t) > elsewhere {
			return ""
		}
	}
	return at
}

// FromPlex is a library on a server of the account's, found at address.
func FromPlex(name string, a *plextv.Account, found plextv.Server, address string) *Server {
	s := Library{Name: name, Kind: "plex", URL: address, Server: found.ID}.With(found.Token)
	s.deviceID, s.account = a.Client, a.Whose()
	s.asked = true // just now
	return s
}

// Adopt gives a library the token that a new sign-in has for its server. The caller holds LockMutation.
func (l Library) Adopt(a *plextv.Account, found plextv.Server) error {
	if err := FromPlex(l.Name, a, found, l.URL).saveToken(false); err != nil {
		return l.unchanged("couldn't save the key of ", ": ", err)
	}
	return nil
}

// DropWithAccount takes away a library that came with an account: its key, and then its line in the settings. The key goes even
// when the line can't. The caller holds LockMutation.
func (l Library) DropWithAccount() error {
	if err := os.Remove(TokenFile(l.Name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return l.unchanged("couldn't remove the key of ", " ("+TokenFile(l.Name)+"): ", err)
	}
	err := config.LibraryEditable(l.Name) // a read-only file may have the line
	if err == nil {
		err = config.DropLibrary(l.Name)
	}
	if err != nil {
		return l.unchanged("couldn't remove ", " from the settings: ", err)
	}
	return nil
}

// unchanged is a change of this library that failed. The log doesn't say which library it was: one that came with an account is
// called after its server, which often has a person's name.
func (l Library) unchanged(before, after string, err error) error {
	return &Error{Msg: unsaved(before+"the library "+l.Name+after, err).Msg, ForLog: LogText(unsaved(before+"a library"+after, err))}
}

type quietly struct{}

// Quietly is for what looks by itself and often, as status does: a server that isn't where it was isn't looked for at plex.tv.
func Quietly(ctx context.Context) context.Context { return context.WithValue(ctx, quietly{}, true) }

// refuses says whether it's the server's no to the token.
func (e *Error) refuses() bool {
	return slices.Contains([]int{http.StatusUnauthorized, http.StatusForbidden, 498}, e.Status) // 498: Plex's "Token Expired"
}

// saysNo is failed, in other words when the server refused the token that plex.tv has for it now: such a library isn't set up
// again by hand.
func (s *Server) saysNo(failed error) error {
	var e *Error
	if s.account == "" || !errors.As(failed, &e) || !e.refuses() {
		return failed
	}
	return &Error{Status: e.Status, Msg: "the server of the library " + s.Name + " refuses the key that plex.tv has for it; try again in a few minutes, " +
		"or sign in again with: rimokon plex login", ForLog: "the library's server refuses the key that plex.tv has for it"}
}

// findAgain asks plex.tv where the server is now, and for its token, when it wasn't reached or refused the token: nil when
// either is another one than before. It asks once.
func (s *Server) findAgain(ctx context.Context, failed error) error {
	var e *Error
	if !errors.As(failed, &e) || !e.away && !e.refuses() {
		return failed
	}
	s.asked = true
	a, err := plextv.Load()
	if err != nil {
		return err
	}
	if s.account != a.ID && s.account != a.Client {
		return &Error{Msg: "the library " + s.Name + " came with another Plex account than the one that's signed in now; set it up again: rimokon plex servers",
			ForLog: "the library is another Plex account's"}
	}
	all, err := a.Servers(ctx)
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err != nil && e.away && s.set != "" && !plextv.SignedOut(err): // this computer may be offline, and back with the server
		s.URL, s.set = s.set, ""
		return nil
	case err != nil && e.away && !plextv.SignedOut(err):
		return failed
	case err != nil:
		return err
	}
	i := slices.IndexFunc(all, func(one plextv.Server) bool { return one.ID == s.Server })
	if i < 0 {
		return &Error{Msg: "your Plex account can't reach the server of the library " + s.Name + " any more: it's gone, or nobody shares it with you now",
			ForLog: "the Plex account can't reach the library's server any more"}
	}
	address, near, err := all[i].Reach(ctx)
	if err != nil {
		return err
	}
	if address == s.URL && all[i].Token == s.token {
		return s.saysNo(failed)
	}
	s.set, s.URL, s.near, s.deviceID = cmp.Or(s.set, s.URL), address, near, a.Client
	s.token = s.With(all[i].Token).token
	s.keep(ctx)
	return nil
}

// keep saves what findAgain found, for the next command. One that can't be saved is asked for again then. A library that was
// removed or changed meanwhile stays as it is.
func (s *Server) keep(ctx context.Context) {
	unlock, err := LockMutation(ctx)
	if err != nil {
		return
	}
	defer unlock()
	all, err := All()
	if err != nil {
		return
	}
	for _, l := range all {
		if l.Name == s.Name && l.Server == s.Server && l.URL == s.set && l.Account() == s.account {
			s.saveToken(false) // (it's only for the next time)
			return
		}
	}
}
