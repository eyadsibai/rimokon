//go:build linux || darwin

// Package plex simulates Plex as Rimokon meets it: plex.tv, where a person signs in and the account's
// servers are listed (Cloud), a Plex Media Server (Server), and Plex's app on a TV (Player). Test-only:
// nothing shipped uses it.
//
//	cloud := plex.StartCloud(t)
//	home := cloud.Server(plex.ServerOptions{Name: "Home"})
//	home.Add(plex.Item{Key: "1", Type: "movie", Title: "Arrival", Length: 116 * time.Minute})
//	home.Watched("1", 10*time.Minute, time.Now())       // in the Plex app, somewhere else
//	tv := plex.StartPlayer(t, plex.PlayerOptions{Host: host, Servers: []*plex.Server{home}})
//	cloud.Link("ABCD")                                  // the person types the code at plex.tv/link
//
// It's written from what Plex itself has published:
//   - https://developer.plex.tv/pms/ (version 1.2.5 of the API, read on 2 January 2027): the sign-in with a
//     code and a key ("Authenticating with Plex"), the account's servers ("Talking to PMS"), and the server's
//     pages with the fields of an item;
//   - https://forums.plex.tv/t/jwt-authentication/931646 and
//     https://forums.plex.tv/t/exchanging-pin-for-jwt-token-941120, where Plex's own people say what the
//     first page leaves out: an old sort of token comes when the key's proof is missing, and a server doesn't
//     take the account's new sort, but the token that the list of servers has for it;
//   - https://github.com/plexinc/plex-media-player/wiki/Remote-control-API (2015): how a player is found,
//     asked and told;
//   - the source of Plex's own players, for what that page doesn't say of their answers:
//     github.com/plexinc/plex-home-theater-public (plex/Remote) and github.com/plexinc/plex-media-player
//     (src/remote); and of Plex's app for Kodi, for the names of the fields in the list of servers:
//     github.com/plexinc/plex-for-kodi (lib/_included_packages/plexnet).
//
// What none of these says is marked ASSUMPTION where it's done. None of it was compared with plex.tv, a
// server or a TV: that needs somebody's account.
package plex

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Request is one that was asked.
type Request struct {
	Method, Path string
	Query        url.Values
	Header       http.Header
	Body         string
}

// Fault is a wrong answer to a path, in place of the right one.
type Fault struct {
	Status   int               // 0: 200
	Body     string            // "" with a Status: what Plex says with it
	Header   map[string]string // besides the usual
	Redirect string            // to there
	Hold     bool              // no answer, until the asker gives up
	Cut      bool              // half an answer, and the connection ends
	After    time.Duration     // the right answer, late: what was asked for is done at once
	Until    <-chan struct{}   // the right answer, once this is closed
	Times    int               // so often; 0: every time
}

// front is what the three have in common: it keeps what was asked, and can be told to misbehave.
type front struct {
	mu     sync.Mutex
	asked  []Request
	faults map[string]*Fault
	ended  chan struct{}
}

func newFront() *front { return &front{faults: map[string]*Fault{}, ended: make(chan struct{})} }

// Say has it answer a path so from now on, or for fault.Times times. One that ends in a / is for all below it too.
func (f *front) Say(path string, fault Fault) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.faults[path] = &fault
}

// fault is what to do for a path, and the path that it was said for.
func (f *front) fault(path string) (string, *Fault) {
	if fault := f.faults[path]; fault != nil {
		return path, fault
	}
	for of, fault := range f.faults {
		if len(of) > 1 && strings.HasSuffix(of, "/") && strings.HasPrefix(path, of) {
			return of, fault
		}
	}
	return "", nil
}

// Mend has it answer a path as it should again.
func (f *front) Mend(path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.faults, path)
}

// Asked is all that was asked, in order.
func (f *front) Asked() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.asked)
}

// Paths are the paths of Asked, each with its method when that isn't GET.
func (f *front) Paths() []string {
	var all []string
	for _, r := range f.Asked() {
		if r.Method != http.MethodGet {
			all = append(all, r.Method+" "+r.Path)
			continue
		}
		all = append(all, r.Path)
	}
	return all
}

// Forget drops what was asked so far.
func (f *front) Forget() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = nil
}

func (f *front) end() { close(f.ended) }

// handler is h behind the front.
func (f *front) handler(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		r.Body = io.NopCloser(strings.NewReader(string(body)))
		f.mu.Lock()
		f.asked = append(f.asked, Request{r.Method, r.URL.Path, r.URL.Query(), r.Header.Clone(), string(body)})
		var how Fault
		if path, fault := f.fault(r.URL.Path); fault != nil {
			how = *fault
			if fault.Times > 0 {
				if fault.Times--; fault.Times == 0 {
					delete(f.faults, path)
				}
			}
		}
		f.mu.Unlock()
		for k, v := range how.Header {
			w.Header().Set(k, v)
		}
		switch {
		case how.Hold:
			select {
			case <-r.Context().Done():
			case <-f.ended:
			}
			panic(http.ErrAbortHandler)
		case how.Redirect != "":
			w.Header().Set("Location", how.Redirect)
			w.WriteHeader(max(how.Status, http.StatusFound))
			return
		case how.Cut:
			w.Header().Set("Content-Length", "4096")
			io.WriteString(w, `{"MediaContainer": {"size": 1, "Metad`)
			panic(http.ErrAbortHandler)
		case how.Status != 0 || how.Body != "":
			text := how.Body
			if text == "" {
				text = page(how.Status)
			}
			w.WriteHeader(max(how.Status, http.StatusOK))
			io.WriteString(w, text)
			return
		case how.After > 0:
			answer := httptest.NewRecorder()
			h(answer, r)
			select {
			case <-time.After(how.After):
			case <-r.Context().Done():
			case <-f.ended:
			}
			maps.Copy(w.Header(), answer.Header())
			w.WriteHeader(answer.Code)
			w.Write(answer.Body.Bytes())
			return
		case how.Until != nil:
			select {
			case <-how.Until:
			case <-r.Context().Done():
			case <-f.ended:
			}
		}
		h(w, r)
	}
}

// page is a refusal as a server says it: "401 Unauthorized", in HTML.
func page(status int) string {
	text := http.StatusText(status)
	return "<html><head><title>" + text + "</title></head><body><h1>" + strconv.Itoa(status) + " " + text + "</h1></body></html>"
}

// refuse answers with one.
func refuse(w http.ResponseWriter, status int) {
	w.Header().Set("Content-Type", "text/html")
	w.Header().Set("X-Plex-Protocol", "1.0")
	w.WriteHeader(status)
	io.WriteString(w, page(status))
}

type object = map[string]any

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// container answers with a MediaContainer. What doesn't ask for JSON gets XML, of its plain fields alone:
// Rimokon reads the server's JSON.
func container(w http.ResponseWriter, r *http.Request, fields object) {
	if strings.Contains(r.Header.Get("Accept"), "json") {
		reply(w, http.StatusOK, object{"MediaContainer": fields})
		return
	}
	w.Header().Set("Content-Type", "text/xml;charset=utf-8")
	el := xml.StartElement{Name: xml.Name{Local: "MediaContainer"}}
	for _, k := range sorted(fields) {
		switch v := fields[k].(type) {
		case string:
			el.Attr = append(el.Attr, attr(k, v))
		case int:
			el.Attr = append(el.Attr, attr(k, strconv.Itoa(v)))
		case bool:
			el.Attr = append(el.Attr, attr(k, map[bool]string{true: "1", false: "0"}[v]))
		}
	}
	e := xml.NewEncoder(w)
	e.EncodeToken(el)
	e.EncodeToken(el.End())
	e.Flush()
}

func attr(name, value string) xml.Attr { return xml.Attr{Name: xml.Name{Local: name}, Value: value} }

func sorted(o object) []string {
	var keys []string
	for k := range o {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
