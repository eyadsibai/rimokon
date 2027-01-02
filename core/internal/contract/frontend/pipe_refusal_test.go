//go:build linux || darwin

package frontend

import (
	"encoding/json"
	"strings"
	"testing"
)

// The Linux remote shows what the TV refused without the words in front of it, with the TV's name among them
// or not. What else the pipe says changes nothing. This runs the window's own code.
func TestTheRemoteReadsWhatThePipeRefused(t *testing.T) {
	_, handler, begins := strings.Cut(read(t, "apps", "linux", "RemotePipe.qml"), "  stderr: SplitParser {\n    onRead: ")
	handler, _, ends := strings.Cut(handler, "\n    }\n  }\n")
	if !begins || !ends {
		t.Fatal("RemotePipe.qml doesn't read what the pipe says any more")
	}
	cases := []struct{ line, shown, talk string }{
		{line: "rimokon: pipe: key: unknown key 'x'", shown: "unknown key 'x'"},
		{line: "rimokon: living: pipe: key: refused: try again", shown: "refused: try again"},
		{line: "rimokon: pipe: move: could not convert string to float: 'x'", shown: "could not convert string to float: 'x'"},
		{line: "rimokon: pipe: pipe: key: a TV called pipe", shown: "a TV called pipe"},
		{line: "rimokon: pipe: key: refused: pipe: key: again", shown: "refused: pipe: key: again"},
		{line: "rimokon: living: pipe: voice: the TV refused to listen", talk: "the TV refused to listen"},
		{line: "rimokon: pipe: voice: the TV refused to listen", talk: "the TV refused to listen"},
		{line: "rimokon: living: the TV doesn't answer"},
		{line: "rimokon: living: off: refused: try again"},
		{line: "rimokon: pipe: config.toml could not be read; using last valid volume settings"},
		{line: "rimokon: living: pipe: key"},
		{line: "warning: a note: here"},
	}
	var lines []string
	for _, c := range cases {
		lines = append(lines, c.line)
	}
	input, err := json.Marshal(lines)
	if err != nil {
		t.Fatal(err)
	}
	var got [][2]string
	decode(t, node(t, string(input), "-e", noFetch+`
var svc = {target: "living"}, pipe = {forTarget: "living"}, pipeErrors = "", keyError = "", talk = "";
var keyErrorClear = {restart() {}}, remote = {hearTalk(how, why) { talk = why }};
const read = `+handler+`
};
console.log(JSON.stringify(JSON.parse(require("fs").readFileSync(0, "utf8")).map(line => {
  keyError = talk = "";
  read(line);
  return [keyError, talk];
})));
`), &got)
	if len(got) != len(cases) {
		t.Fatalf("%d answers for %d lines", len(got), len(cases))
	}
	for i, c := range cases {
		if got[i] != [2]string{c.shown, c.talk} {
			t.Errorf("%q: it shows %q, and of talking %q; want %q and %q", c.line, got[i][0], got[i][1], c.shown, c.talk)
		}
	}
}
