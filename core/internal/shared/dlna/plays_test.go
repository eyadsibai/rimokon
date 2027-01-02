package dlna

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestWhatATVSaysItPlays(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		sink   string
		want   []string
	}{
		{"types", 200, "http-get:*:audio/FLAC:*,http-get:*:audio/L16;rate=44100;channels=2:DLNA.ORG_PN=LPCM, http-get:*:audio/mpeg:DLNA.ORG_PN=MP3;DLNA.ORG_OP=01",
			[]string{"audio/flac", "audio/l16", "audio/mpeg"}},
		{"once each", 200, "http-get:*:audio/mpeg:DLNA.ORG_PN=MP3,http-get:*:audio/mpeg:*", []string{"audio/mpeg"}},
		{"only over HTTP", 200, "rtsp-rtp-udp:*:audio/mpeg:*,internal:192.0.2.1:audio/wav:*,http-get:*:audio/wav:*", []string{"audio/wav"}},
		{"any", 200, "http-get:*:*:*", []string{"*"}},
		{"nothing", 200, "", nil},
		{"something else", 200, "http-get,:::,http-get:*::*", nil},
		{"no answer to that", 404, "http-get:*:audio/wav:*", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asked := ""
			tv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				asked = r.Header.Get("SOAPAction")
				w.WriteHeader(tc.status)
				fmt.Fprintf(w, "<Envelope><Body><Source></Source><Sink>%s</Sink></Body></Envelope>", tc.sink)
			}))
			defer tv.Close()
			if got := (&Player{manager: tv.URL}).Plays(t.Context()); !slices.Equal(got, tc.want) {
				t.Errorf("it plays %q, not %q", got, tc.want)
			}
			if asked != `"urn:schemas-upnp-org:service:ConnectionManager:1#GetProtocolInfo"` {
				t.Errorf("it was asked %s", asked)
			}
		})
	}
	if got := (&Player{ctrl: "http://127.0.0.1:1/"}).Plays(t.Context()); got != nil {
		t.Errorf("a TV with nowhere to ask it plays %q", got)
	}
}

// Where it says what it plays is found with the player. One at another address isn't asked, and none is
// no reason not to cast.
func TestAPlayersListIsAtTheTV(t *testing.T) {
	for where, found := range map[string]bool{"/cm": true, "http://192.0.2.9/cm": false, "": false} {
		service := ""
		if where != "" {
			service = "<service><serviceType>" + connectionManager + "</serviceType><controlURL>" + where + "</controlURL></service>"
		}
		tv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprintf(w, "<root><device><UDN>uuid:a</UDN><serviceList><service><serviceType>%s</serviceType><controlURL>/av</controlURL></service>%s</serviceList></device></root>", AVT, service)
		}))
		got := readPlayer(t.Context(), "127.0.0.1", tv.URL+"/dmr.xml", map[string]bool{"127.0.0.1": true})
		tv.Close()
		want := ""
		if found {
			want = tv.URL + "/cm"
		}
		if got.err != nil || got.ctrl != tv.URL+"/av" || got.manager != want {
			t.Errorf("with its list at %q: %+v", strings.TrimPrefix(where, "http://"), got)
		}
	}
}
