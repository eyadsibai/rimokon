package web

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

// The cast's card opens its queue, and plays what's picked there (#264). Titles come from outside, so they
// go in as text. What's picked goes with its address: the queue may have changed since the page asked.
func TestPage_OpensTheQueue(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page's queue")
	}
	out, err := exec.Command(node, "-e", inWords(t)+pageCard+`
const asked = [], act = (...a) => asked.push(a);
`+pageSection(t, pageText(t), "function el(tag", "let switching")+`
const queue = [{ title: "Harbour", src: "/v/a", duration: 600 }, { title: "<b>Boats</b>", src: "/v/b", duration: 0 }, { title: "Rain", src: "/v/c", duration: 75 }];
const rows = () => $("queue").kids.map((row) => [...row.kids.map((k) => k.textContent), row.attrs["aria-current"] ? "now" : ""].join("|")).join(" ");
const say = (what) => console.log(what + ": " + ($("now-queue").hidden ? "no button" : "button " + $("now-queue").attrs["aria-expanded"]) + ", " + ($("queue").hidden ? "closed" : rows()));
const show = (c) => showCast({ state: "playing", index: 1, queue, ...c });
show({}); say("three");
$("now-queue").click(); say("opened");
const before = $("queue").kids[2]; show({ position: 9 }); console.log("the same rows: " + (before === $("queue").kids[2]));
$("queue").kids[2].click(); $("queue").kids[1].click();
show({ state: "error", message: "gone" }); $("queue").kids[1].click();
show({ index: 2 }); say("the last");
show({ queue: queue.slice(0, 1), index: 0 }); say("one");
show({ group: [{ name: "den", state: "playing" }] }); say("a broadcast");
show({}); showPages({ page: 1, pages: 4 }); say("a presentation");
show({}); $("now-queue").click(); say("closed again");
console.log(JSON.stringify(asked));
`).CombinedOutput()
	want := `three: button false, closed
opened: button true, 1|Harbour|10:00| 2|<b>Boats</b>||now 3|Rain|1:15|
the same rows: true
the last: button true, 1|Harbour|10:00| 2|<b>Boats</b>|| 3|Rain|1:15|now
one: no button, closed
a broadcast: no button, closed
a presentation: no button, closed
closed again: button false, closed
[["cast",{"cmd":"jump","n":3,"src":"/v/c"}],["cast",{"cmd":"jump","n":2,"src":"/v/b"}]]
`
	if err != nil || string(out) != want {
		t.Errorf("%v: the page shows\n%s, want\n%s", err, out, want)
	}
}

// A place in the queue is taken only while it still has what the page showed there.
func TestCastPlaysWhatWasPicked(t *testing.T) {
	_, b := newFake(t)
	var ran []string
	says := `{"state":"playing","index":0,"queue":[{"title":"a","src":"/v/a"},{"title":"b","src":"/v/b"}]}`
	b.run1 = func(args []string, _ time.Duration, _ string) (bool, string) {
		if strings.Join(args, " ") == "cast status --json" {
			return true, says
		}
		ran = append(ran, strings.Join(args, " "))
		return true, ""
	}
	for _, body := range []string{`{"cmd":"jump","n":2,"src":"/v/b"}`, `{"cmd":"back"}`, `{"cmd":"forward"}`} {
		if a, err := b.cast(asked(t, body)); err != nil || !a.ok {
			t.Errorf("%s: %+v, %v", body, a, err)
		}
	}
	for _, body := range []string{`{"cmd":"jump"}`, `{"cmd":"jump","n":0,"src":"/v/a"}`, `{"cmd":"jump","n":"1","src":"/v/a"}`, `{"cmd":"jump","n":1}`,
		`{"cmd":"jump","n":1.5,"src":"/v/a"}`, `{"cmd":"seek"}`} {
		if _, err := b.cast(asked(t, body)); err == nil {
			t.Errorf("%s was taken", body)
		}
	}
	for _, now := range []string{says, `{"state":"idle"}`, `no`} {
		says = now
		for _, body := range []string{`{"cmd":"jump","n":1,"src":"/v/b"}`, `{"cmd":"jump","n":3,"src":"/v/b"}`} {
			if a, err := b.cast(asked(t, body)); err != nil || a.ok || a.msg != "the queue has changed; pick again" {
				t.Errorf("%s in %s: %+v, %v", body, now, a, err)
			}
		}
	}
	if want := "cast jump 2, cast seek -10, cast seek +10"; strings.Join(ran, ", ") != want {
		t.Errorf("ran %q, want %s", ran, want)
	}
}

// asked is a request's body.
func asked(t *testing.T, body string) object {
	t.Helper()
	v, ok := parse([]byte(body))
	o, _ := v.(object)
	if !ok || o == nil {
		t.Fatalf("not an object: %s", body)
	}
	return o
}
