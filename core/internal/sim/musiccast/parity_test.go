//go:build linux || darwin

package musiccast

import (
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/sim/simtest"
)

// The tests replay recorded traffic. These rules affect how replies are compared:
//
//   - /_sim/set requires a JSON object in UTF-8. It rejects NaN and a byte order mark.
//     It replaces a lone surrogate with U+FFFD.
//   - A boolean cannot set a response code.
//   - Start rejects addresses outside this machine.
//   - HTTP rejects malformed requests with 400. It drains chunked bodies and GET bodies
//     so the next request starts in the right place.
//   - The server trims trailing spaces and tabs from header values.
//     A silent reply closes the connection after 30 seconds.
//
// See sim_test.go for the exact 501 reply to unsupported methods.
var tv = simtest.TV{
	Start:   func() (simtest.Sim, error) { return Start(Options{Port: port}) },
	Control: port,
	Reset:   `{"reset": true}`,
	Names:   func(string) [][2]string { return nil },
}

// Use a high port so the tests can bind it without privileges.
const port = 8080

// Replay requests from both modes of the speaker tests and the log tests.
func TestParity_Recorded(t *testing.T) {
	simtest.Turn(t)
	tv.Check(t, "recorded", simtest.Load(t, "testdata/recorded.jsonl"))
}

func get(path string) simtest.Step {
	return simtest.Step{Op: "http", Method: "GET", Port: port, Path: path}
}

func post(path, body string) simtest.Step {
	return simtest.Step{Op: "http", Method: "POST", Port: port, Path: path, Body: body}
}

func set(changes string) simtest.Step { return post("/_sim/set", changes) }

func yxc(call string) simtest.Step { return get("/YamahaExtendedControl/v1/" + call) }

var state = get("/_sim/state")

// Every call, and its arguments right and wrong.
func TestParity_Calls(t *testing.T) {
	simtest.Turn(t)
	steps := []simtest.Step{yxc("system/getFeatures"), yxc("main/getStatus"), yxc("zone2/getStatus"), yxc("zone3/getStatus"),
		yxc("system/getStatus"), yxc("main/getFeatures"), yxc("main"), yxc("main/"), yxc(""), yxc("main/getStatus/x"),
		yxc("Main/getStatus"), yxc("main/getstatus"), yxc("main/getStatus?x=1"), yxc("main/getStatus#x"), yxc("main//getStatus"),
		yxc("main%2FgetStatus"), yxc("system/getFeatures?x"), get("/YamahaExtendedControl/v1"), get("/YamahaExtendedControl/v2/main/getStatus"),
		get("//YamahaExtendedControl/v1/main/getStatus")}
	for _, v := range []string{"0", "161", "162", "-1", "80", "", "x", "%207%20", "+9", "%D9%A3", "1_0", "٣", "5.0", "1e1", "%35", "9+",
		"99999999999999999999999", "-0", "00042"} {
		steps = append(steps, yxc("main/setVolume?volume="+v), yxc("main/getStatus"))
	}
	steps = append(steps, yxc("main/setVolume"), yxc("main/setVolume?volume=5&volume=6"), yxc("main/getStatus"),
		yxc("main/setVolume?volume=7#x"), yxc("main/setVolume?volume"), yxc("main/setVolume?&volume=8&"), yxc("main/getStatus"),
		yxc("zone2/setVolume?volume=61"), yxc("zone2/setVolume?volume=60"), yxc("zone2/setVolume?volume=31"), yxc("zone2/getStatus"),
		yxc("zone3/setVolume?volume=1"))
	for _, e := range []string{"true", "false", "True", "", "1", "on", "true%20", "%74rue"} {
		steps = append(steps, yxc("main/setMute?enable="+e), yxc("main/getStatus"))
	}
	steps = append(steps, yxc("main/setMute"), yxc("main/setPower?power=on"), yxc("main/setInput?input=hdmi2"), yxc("zone2/setMute?enable=true"),
		yxc("zone2/getStatus"), state)
	// a response code, and no range
	steps = append(steps, set(`{"code": 5}`), yxc("main/getStatus"), yxc("main/setVolume?volume=3"), yxc("system/getFeatures"),
		yxc("zone9/getStatus"), yxc("main/nothing"), set(`{"code": -0}`), yxc("main/getStatus"), set(`{"code": 99999999999999999999999}`),
		yxc("main/setMute?enable=false"), yxc("system/getFeatures"), set(`{"code": 0, "no_range": true}`), yxc("system/getFeatures"),
		set(`{"no_range": 0}`), yxc("system/getFeatures"), state)
	tv.Check(t, "calls", steps)
}

// /_sim/set: each value right and wrong, which is reported first, and that a refused one
// changes nothing but a reset.
func TestParity_Set(t *testing.T) {
	simtest.Turn(t)
	var steps []simtest.Step
	for _, b := range []string{
		`{"zones": {"main": {"volume": 0}}}`, `{"zones": {"main": {"mute": true, "volume": 161}}}`, `{"zones": {}}`,
		`{"zones": {"zone3": {"volume": 5}}}`, `{"zones": {"zone4": {}}}`, `{"zones": {"main": {"extra": [1, {"a": null}], "min": 10}}}`,
		`{"zones": {"main": {"max": 10000000000000000000000000}}}`, `{"zones": {"main": {"min": -0, "step": -5}}}`,
		`{"zones": {"main": {"volume": 1.0}}}`, `{"zones": {"main": {"volume": true}}}`, `{"zones": {"main": {"volume": null}}}`,
		`{"zones": {"main": {"volume": "1"}}}`, `{"zones": {"main": {"mute": 1}}}`, `{"zones": {"main": {"mute": null}}}`,
		`{"zones": {"main": 5}}`, `{"zones": []}`, `{"zones": null}`, `{"zones": {"main": {"min": 1}, "zone2": {"max": "x"}}}`,
		`{"mode": "drip"}`, `{"mode": "loud"}`, `{"mode": null}`, `{"mode": ["ok"]}`, `{"mode": "ok"}`,
		`{"code": 3}`, `{"code": 1.5}`, `{"code": "3"}`, `{"code": null}`, `{"code": 0}`,
		`{"no_range": true}`, `{"no_range": ""}`, `{"no_range": [0]}`, `{"no_range": null}`, `{"no_range": false}`,
		`{"reset": true}`, `{"reset": true, "mode": "nope"}`, `{"mode": "huge", "reset": true}`, `{"reset": 0, "code": 2}`,
		`{"clear": true}`, `{"clear": 0}`, `{"unknown": 1}`, `{}`, `[]`, `null`, ``, `5`, `"x"`,
		`{"code": "x", "zones": 1}`, `{"mode": 1, "code": "x"}`, `{"zones": {"main": {"volume": 5}}, "mode": 1}`,
		`{"zones": {"zone7": {"volume": 3, "mute": true}, "main": {"step": 4}}, "code": 0, "mode": "ok", "no_range": false, "clear": true}`,
	} {
		steps = append(steps, set(b), state)
	}
	steps = append(steps, yxc("system/getFeatures"), yxc("zone7/getStatus"), yxc("zone7/setVolume?volume=161"), yxc("zone7/setVolume?volume=162"),
		yxc("zone3/getStatus"), state)
	tv.Check(t, "set", steps)
}

// Each way to answer.
func TestParity_Modes(t *testing.T) {
	simtest.Turn(t)
	var steps []simtest.Step
	for _, mode := range Modes {
		if mode == "huge" { // (once is enough: its answer is 300 KiB)
			steps = append(steps, set(`{"mode": "huge"}`), yxc("main/getStatus"), set(`{"clear": true}`))
			continue
		}
		steps = append(steps, set(`{"mode": "`+mode+`"}`), yxc("main/getStatus"), yxc("main/setVolume?volume=42"),
			yxc("system/getFeatures"), yxc("zone9/getStatus"), set(`{"code": 7}`), yxc("main/getStatus"), set(`{"code": 0}`),
			get("/_sim/redirected"), get("/nothing"), state, set(`{"mode": "ok", "zones": {"main": {"volume": 80}}, "clear": true}`))
	}
	steps = append(steps, set(`{"mode": "redirect"}`), yxc("main/getStatus"), get("/_sim/redirected"), get("/_sim/redirected?x"), state)
	tv.Check(t, "modes", steps)
}

// The endpoints for tests: what's there, and what isn't.
func TestParity_Paths(t *testing.T) {
	simtest.Turn(t)
	steps := []simtest.Step{state, get("/_sim/state?x=1"), get("/_sim/state/"), get("//_sim/state"), get("///_sim/state"),
		get("/_sim/set"), get("/"), get("/_sim/"), get("/_SIM/STATE"), get("/_sim/st%61te"), get("/_sim/redirected/"),
		post("/_sim/state", `{"mode": "drip"}`), post("/", ""), post("/_sim/set/", `{"mode": "drip"}`),
		post("//_sim/set", `{"code": 1}`), post("/_sim/set?x=1", `{"mode": "drip"}`), post("/YamahaExtendedControl/v1/main/getStatus", ""),
		state,
		{Op: "again", Port: port, Path: "/YamahaExtendedControl/v1/main/getStatus"},
		{Op: "raw", Port: port, Text: "GET /YamahaExtendedControl/v1/main/getStatus HTTP/1.1\r\nHost: s\r\nConnection: close\r\n\r\n"},
		{Op: "raw", Port: port, Text: "GET /_sim/state HTTP/1.0\r\n\r\n"},
		{Op: "raw", Port: port, Text: "POST /_sim/set HTTP/1.1\r\nHost: s\r\nContent-Length: 11\r\nConnection: close\r\n\r\n{\"code\": 2}"},
		{Op: "raw", Port: port, Text: "GET /_sim/sta"},
		state}
	tv.Check(t, "paths", steps)
}
