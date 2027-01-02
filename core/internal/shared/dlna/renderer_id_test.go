package dlna

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func (r *rendererFixture) id(t *testing.T, description string) (string, bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	return RendererID(ctx, r.host, description)
}

// It's searched for at its address the first time, and then it's read where it was, whatever the firewall does.
func TestRendererIDBehindAFirewall(t *testing.T) {
	r := rendererWithFirewall(t)
	for _, search := range []bool{true, false} {
		r.ssdp.Enable(search)
		if id, said := r.id(t, ""); id != "uuid:fixture" || !said {
			t.Errorf("searched for: %v: %q, %v", search, id, said)
		}
	}
	if n := r.reads.Load(); n != 2 {
		t.Errorf("its description was read %d times", n)
	}
	// Another that has come to the same place is told, and doesn't get the place of the one before it in a cast
	r.changed.Store(true)
	before, err := os.ReadFile(hintPath(r.host))
	if err != nil {
		t.Fatal(err)
	}
	if id, said := r.id(t, ""); id != "uuid:replacement" || !said {
		t.Errorf("another: %q, %v", id, said)
	}
	if after, err := os.ReadFile(hintPath(r.host)); err != nil || string(after) != string(before) {
		t.Errorf("the next cast reads %s, %v", after, err)
	}
}

// Its description is at another port after a restart, and the one before it hangs.
func TestRendererIDAfterARestart(t *testing.T) {
	r := rendererWithFirewall(t)
	r.id(t, "")
	r.moved.Store(true)
	r.hang.Store(true)
	if id, said := r.id(t, ""); id != "uuid:fixture" || !said {
		t.Errorf("%q, %v", id, said)
	}
	select {
	case <-r.stopped:
	case <-time.After(2 * time.Second):
		t.Error("the old one is still being read")
	}
	r.hang.Store(false)
	r.ssdp.Enable(false)
	r.open(t, r.second) // a cast has it from there too
}

// An answer to a search has said where the description is, so that nothing is searched for again.
func TestRendererIDWhereAnAnswerSays(t *testing.T) {
	r := rendererWithFirewall(t)
	r.ssdp.Enable(false)
	if id, said := r.id(t, r.second+"/description.xml"); id != "uuid:fixture" || !said {
		t.Errorf("%q, %v", id, said)
	}
	if _, err := os.Stat(hintPath(r.host)); err == nil {
		t.Error("it's noted, though it may be anybody's")
	}
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("another device was asked") }))
	defer other.Close()
	another := strings.Replace(other.URL, "127.0.0.1", "localhost", 1) // by a name: a Mac has no second address for it
	for _, elsewhere := range []string{another + "/dmr.xml", "file:///dmr.xml", r.second + "/nothing.xml", "nonsense"} {
		if id, said := r.id(t, elsewhere); id != "" || said {
			t.Errorf("%s: %q, %v", elsewhere, id, said)
		}
	}
}

// What has no player isn't a renderer, and one that says nothing doesn't hold a command up.
func TestRendererIDOfNone(t *testing.T) {
	r := rendererWithFirewall(t)
	r.noService.Store(true)
	if id, said := r.id(t, ""); id != "" || said {
		t.Errorf("without a player: %q, %v", id, said)
	}
	r.noService.Store(false)
	r.id(t, "")
	r.down.Store(true)
	if id, said := r.id(t, ""); id != "" || said || r.downs.Load() != 1 {
		t.Errorf("one that can't say it yet: %q, %v, and it was asked %d times", id, said, r.downs.Load())
	}
	r.down.Store(false)
	r.hang.Store(true)
	r.ssdp.Enable(false)
	start := time.Now()
	if id, said := r.id(t, ""); id != "" || said || time.Since(start) > 3*time.Second {
		t.Errorf("one that hangs: %q, %v after %v", id, said, time.Since(start))
	}
	r.hang.Store(false)
	t.Setenv("RIMOKON_DLNA_PORT", "nonsense") // the command says so
	if id, said := r.id(t, ""); id != "" || said {
		t.Errorf("with no port: %q, %v", id, said)
	}
}

func TestUDNOf(t *testing.T) {
	const service = "<serviceList><service><serviceType>" + AVT + "</serviceType><controlURL>/av</controlURL></service></serviceList>"
	device := func(id, rest string) string { return "<device><UDN>" + id + "</UDN>" + rest + "</device>" }
	for name, tc := range map[string]struct{ xml, want string }{
		"one device":                    {device("uuid:a", service), "uuid:a"},
		"the player in a device in one": {device("uuid:a", "<serviceList/><deviceList>"+device("uuid:b", "")+device("uuid:c", service)+device("uuid:d", "")+"</deviceList>"), "uuid:c"},
		"spaces around it":              {device("\n uuid:a\t", service), "uuid:a"},
		"XML that isn't quite right":    {"<friendlyName>Tom & Jerry</friendlyName>" + device("uuid:a", service), "uuid:a"},
		"the id after the services":     {"<device>" + service + "<UDN>uuid:a</UDN></device>", "uuid:a"},
		"no id":                         {"<device>" + service + "</device>", "none"},
	} {
		if got := udnOf("<root>" + tc.xml + "</root>"); got != tc.want {
			t.Errorf("%s: %q", name, got)
		}
	}
	if strings.HasPrefix(udnOf(""), "uuid:") {
		t.Error("one without an id looks like one with it")
	}
}
