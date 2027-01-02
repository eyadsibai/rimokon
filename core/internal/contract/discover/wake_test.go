//go:build linux || darwin

package discover

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eclipse/paho.mqtt.golang/packets"
	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/drivers/androidtv/remotev2"
	"github.com/eyadsibai/rimokon/core/internal/shared/pair"
	"github.com/eyadsibai/rimokon/core/internal/sim/mqtt"
)

// What turns a TV on while nobody is at the computer: a timer's `on`, and one from Home Assistant. An LG or a
// Samsung that's off takes a wake packet, which goes to the whole network, so these run in a contract.WakeLab. A
// program listens there as such a TV does, and says what came.

const wakeMAC = "aa:bb:cc:dd:ee:0f"

// woken is what a TV hears of one `on`: the packet by both of its broadcast addresses, on both ports.
const woken = wakeMAC + " by 192.0.2.255:7\n" + wakeMAC + " by 192.0.2.255:9\n" +
	wakeMAC + " by 255.255.255.255:7\n" + wakeMAC + " by 255.255.255.255:9\n"

// silent is an address in a WakeLab where nothing answers at all.
const silent = "192.0.2.21"

const discoveryOff = "[discovery]\ndisabled = true\n"

// ear hears the wake packets that are sent in a WakeLab.
type ear chan string

func listen() (ear, error) {
	e := make(ear, 64)
	for _, at := range []string{"192.0.2.255", "255.255.255.255"} {
		for _, port := range []int{9, 7} {
			c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(at), Port: port})
			if err != nil {
				return nil, err
			}
			go func() {
				for packet := make([]byte, 2048); ; {
					n, _, err := c.ReadFromUDP(packet)
					if err != nil {
						return
					}
					e <- fmt.Sprintf("%s by %s:%d", sleeper(packet[:n]), at, port)
				}
			}()
		}
	}
	return e, nil
}

// sleeper is the MAC address that a wake packet is for.
func sleeper(packet []byte) string {
	if len(packet) != 102 || !bytes.Equal(packet, append(bytes.Repeat([]byte{0xff}, 6), bytes.Repeat(packet[6:12], 16)...)) {
		return fmt.Sprintf("%x, which is no wake packet,", packet)
	}
	return net.HardwareAddr(packet[6:12]).String()
}

// heard waits for that many packets, and for one too many.
func (e ear) heard(wanted int) (all []string) {
	for end := time.After(20 * time.Second); len(all) < wanted; {
		select {
		case one := <-e:
			all = append(all, one)
		case <-end:
			wanted = 0
		}
	}
	for {
		select {
		case one := <-e:
			all = append(all, one)
		case <-time.After(200 * time.Millisecond):
			slices.Sort(all)
			return all
		}
	}
}

func say(heard []string) {
	for _, one := range heard {
		fmt.Println(one)
	}
}

// hearsWakes is hears-wakes WANTED COMMAND...: it runs the command, and then says which wake packets were sent.
func hearsWakes(args []string) int {
	wanted, _ := strconv.Atoi(args[0])
	e, err := listen()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	cmd := exec.Command(args[1], args[2:]...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		wanted = 0
	}
	say(e.heard(wanted))
	return cmd.ProcessState.ExitCode()
}

// homeAssistant is home-assistant RIMOKON KEY PAYLOAD WANTED: a broker with `rimokon mqtt` connected to it, and
// somebody there who uses one control. It says which wake packets that sent. With none wanted, it waits until the
// bridge has refused.
func homeAssistant(args []string) int {
	fail := func(what any) int { fmt.Fprintln(os.Stderr, "home-assistant:", what); return 2 }
	beam, key, payload := args[0], args[1], args[2]
	wanted, _ := strconv.Atoi(args[3])
	e, err := listen()
	if err != nil {
		return fail(err)
	}
	broker, err := mqtt.Start()
	if err != nil {
		return fail(err)
	}
	broker.Close()
	if broker.Listener, err = net.Listen("tcp4", brokerAt); err != nil { // the address in mqtt.json
		return fail(err)
	}
	broker.Limit = time.Minute
	go broker.Serve()
	bridge := exec.Command(beam, "mqtt")
	said, err := bridge.StderrPipe()
	if err == nil {
		err = bridge.Start()
	}
	if err != nil {
		return fail(err)
	}
	refused, over := make(chan bool, 1), make(chan bool)
	go func() {
		defer close(over)
		for lines := bufio.NewScanner(said); lines.Scan(); {
			fmt.Fprintln(os.Stderr, lines.Text())
			if strings.HasSuffix(lines.Text(), " "+key) {
				select {
				case refused <- true:
				default:
				}
			}
		}
	}()
	defer func() {
		bridge.Process.Signal(syscall.SIGTERM)
		<-over
		bridge.Wait()
	}()
	topic, online, late := "", false, time.After(30*time.Second)
	for topic == "" || !online {
		select {
		case p := <-broker.In:
			if strings.HasSuffix(p.TopicName, "_"+key+"/config") {
				var control struct {
					Command string `json:"command_topic"`
				}
				if err := json.Unmarshal(p.Payload, &control); err != nil {
					return fail(err)
				}
				topic = control.Command
			}
			if strings.HasSuffix(p.TopicName, "/available") && strings.Count(p.TopicName, "/") == 2 {
				online = string(p.Payload) == "online"
			}
		case err := <-broker.Done:
			return fail(fmt.Sprint("the bridge left: ", err))
		case <-late:
			return fail("the bridge offered no " + key)
		}
	}
	go func() {
		for range broker.In { // what it says from now on is nothing to this test
		}
	}()
	press := packets.NewControlPacket(packets.Publish).(*packets.PublishPacket)
	press.TopicName, press.Payload = topic, []byte(payload)
	broker.Send <- press
	if wanted == 0 {
		select {
		case <-refused:
		case <-late:
			return fail("the bridge didn't refuse")
		}
	}
	say(e.heard(wanted))
	return 0
}

const brokerAt = "127.0.0.1:1883"

// asleep is a home with a TV that's off, in a lab where a wake packet can be heard.
func asleep(t *testing.T, kind, settings string) *home {
	t.Helper()
	t.Parallel()
	h := newHomeIn(t, contract.WakeLab(t))
	h.Install("hears-wakes")
	h.Install("home-assistant")
	host := contract.LabAsleep
	if kind == "firetv" { // one that refuses a connection is on, and its debugging is off
		host = silent
	}
	h.write("default = 'den'\n[tv.den]\nkind = '" + kind + "'\nhost = '" + host + "'\nmac = '" + wakeMAC + "'\n" + settings)
	if kind == "androidtv" { // nothing is asked of one that Rimokon isn't paired with
		cert, key, err := remotev2.MakeIdentity("Rimokon")
		if err != nil {
			t.Fatal(err)
		}
		h.settings("keys/androidtv-cert.pem", string(cert))
		h.settings("keys/androidtv-key.pem", string(key))
		h.settings("keys/den.androidtv-fingerprint", strings.Repeat("1f", 32)) // the TV's, which pairing saves
	}
	return h
}

// settings is a file next to the settings, in a folder that may not be there yet.
func (h *home) settings(name, text string) {
	h.t.Helper()
	name = filepath.Join(filepath.Dir(config), name)
	if err := os.MkdirAll(filepath.Dir(h.Path(name)), 0o700); err != nil {
		h.t.Fatal(err)
	}
	h.File(name, text, 0o600)
}

// schedule is a file of the schedules'.
func (h *home) schedule(name string) string {
	return filepath.Join(filepath.Dir(logFile), "schedule", name)
}

// planned adds a schedule that's due now.
func (h *home) planned(action ...string) {
	h.t.Helper()
	h.Stub("systemctl", "exit 0")
	now := time.Now().UTC()
	// The next minute's too, as this one may end before the worker looks
	for _, at := range []time.Time{now, now.Add(time.Minute)} {
		add := append([]string{"schedule", "add", "daily", at.Format("15:04"), "--zone", "UTC", "-t", "=den"}, action...)
		if r := h.lab.Beam(h.Home, nil, add...); r.Code != 0 {
			h.t.Fatalf("%q: exit %d, %q", add, r.Code, r.Err)
		}
	}
	// It was there before this minute began
	made := regexp.MustCompile(`"created":\s*"[^"]*"`).ReplaceAllString(h.read(h.schedule("schedules.json")),
		`"created":"`+now.AddDate(0, 0, -2).Format(time.RFC3339)+`"`)
	h.File(h.schedule("schedules.json"), made, 0o600)
}

// worker runs what the timer runs each minute, with what its unit says of Rimokon's variables.
func (h *home) worker(wanted int) *contract.LabResult {
	h.t.Helper()
	env := []string{"BEAM_NO_DISCOVERY="}
	for _, set := range regexp.MustCompile(`Environment="((?:BEAM|RIMOKON)_\w+=\w*)"`).FindAllStringSubmatch(h.read(h.schedule("rimokon-schedule.service")), -1) {
		env = append(env, set[1])
	}
	return h.lab.Run(h.With(env...), nil, "hears-wakes", strconv.Itoa(wanted), h.Path("install/bin/beam"), "--sleep-timer", "schedule-worker")
}

// lastResults are what rimokon schedule list says became of the schedules that ran.
func (h *home) lastResults() (all []string) {
	h.t.Helper()
	r := h.lab.Beam(h.Home, nil, "schedule", "list", "--json")
	var listed []struct {
		Last string `json:"last_result"`
	}
	if err := json.Unmarshal([]byte(r.Out), &listed); err != nil || r.Code != 0 {
		h.t.Fatalf("schedule list: exit %d, %q %q: %v", r.Code, r.Out, r.Err, err)
	}
	for _, s := range listed {
		if s.Last != "" {
			all = append(all, s.Last)
		}
	}
	return all
}

// shared has this much of mqtt.json's export reviewed.
func (h *home) shared(export string) {
	h.t.Helper()
	h.settings("mqtt.json", `{"broker":"mqtt://`+brokerAt+`","local_plaintext":true,"username":"owner","password":"do-not-print","export":[`+export+`]}`)
	if r := h.lab.Beam(h.Home, nil, "mqtt", "review"); r.Code != 0 {
		h.t.Fatalf("mqtt review: exit %d, %q", r.Code, r.Err)
	}
}

// uses runs rimokon mqtt and a broker, and uses one control there.
func (h *home) uses(key, payload string, wanted int) *contract.LabResult {
	h.t.Helper()
	return h.lab.Run(h.on(), nil, "home-assistant", h.Path("install/bin/beam"), key, payload, strconv.Itoa(wanted))
}

// That the lab shows a wake packet: what a person types sends one.
func TestWake_ByHand(t *testing.T) {
	for _, kind := range []string{"lg", "samsung", "androidtv", "firetv"} {
		t.Run(kind, func(t *testing.T) {
			h := asleep(t, kind, "")
			if r := h.lab.Run(h.on(), nil, "hears-wakes", "4", h.Path("install/bin/beam"), "on"); r.Code != 0 || !strings.HasSuffix(r.Out, "\n"+woken) {
				t.Errorf("exit %d, %q %q", r.Code, r.Out, r.Err)
			}
		})
	}
	t.Run("from the desktop's palette", func(t *testing.T) {
		asleep(t, "lg", "").fromThePalette(4).Want(0, woken, "")
	})
}

// fromThePalette picks a scene that turns the TV on, as a desktop's command palette does.
func (h *home) fromThePalette(wanted int) *contract.LabResult {
	h.t.Helper()
	h.settings("scenes/evening", "on\n")
	r := h.lab.Beam(h.Home, nil, "palette", "--json")
	var rows []struct{ ID, Kind, Name string }
	if err := json.Unmarshal([]byte(r.Out), &rows); err != nil {
		h.t.Fatalf("the palette: exit %d, %q %q: %v", r.Code, r.Out, r.Err, err)
	}
	for _, row := range rows {
		if row.Kind == "scene" && row.Name == "evening" {
			return h.lab.Run(h.on(), nil, "hears-wakes", strconv.Itoa(wanted), h.Path("install/bin/beam"), "palette", "--run", row.ID)
		}
	}
	h.t.Fatalf("the palette has no such scene: %q", r.Out)
	return nil
}

// A Samsung says its Wi-Fi's MAC address of itself, so that's the one saved, also of a TV on a cable. That wakes by the
// cable's, which Rimokon knows from where the TV took its token.
func TestWake_ASamsungOnACable(t *testing.T) {
	const cable, token = "aa:bb:cc:dd:ee:1f", "12345678"
	h := asleep(t, "samsung", "")
	h.settings("keys/den.samsung-token", token)
	if err := pair.TookAt(filepath.Join(filepath.Dir(h.Path(config)), "keys/den.samsung-token"), token, strings.ReplaceAll(cable, ":", "")); err != nil {
		t.Fatal(err)
	}
	r := h.lab.Run(h.on(), nil, "hears-wakes", "8", h.Path("install/bin/beam"), "on")
	if want := "\n" + woken + strings.ReplaceAll(woken, wakeMAC, cable); r.Code != 0 || !strings.HasSuffix(r.Out, want) {
		t.Errorf("exit %d, %q %q", r.Code, r.Out, r.Err)
	}
}

func TestWake_ATimersOn(t *testing.T) {
	for _, kind := range []string{"lg", "samsung", "androidtv", "firetv"} {
		t.Run(kind, func(t *testing.T) {
			h := asleep(t, kind, "")
			h.planned("on")
			r := h.worker(4)
			got := h.lastResults()
			if !slices.Equal(slices.Compact(slices.Clone(got)), []string{"succeeded"}) {
				t.Errorf("the last result: %q", got)
			}
			// A Fire TV takes 10 s to be given up, so the minute may end, and the next one's schedule runs as well
			heard := ""
			for packet := range strings.Lines(woken) {
				heard += strings.Repeat(packet, max(1, len(got)))
			}
			r.Want(0, heard, "")
		})
	}
}

func TestWake_HomeAssistantsOn(t *testing.T) {
	for _, kind := range []string{"lg", "samsung", "androidtv", "firetv", "roku"} {
		t.Run(kind, func(t *testing.T) {
			h := asleep(t, kind, "")
			h.shared(`{"kind":"tv","name":"den"}`)
			h.uses("power", "ON", 4).WantMatch(0, woken, `(rimokon|beam): mqtt: connected, sharing den\n`)
		})
	}
	t.Run("in a scene", func(t *testing.T) {
		h := asleep(t, "lg", "")
		h.inAScene("on")
		h.uses("activate", "PRESS", 4).WantMatch(0, woken, `(rimokon|beam): mqtt: connected, sharing den, evening\n`)
	})
}

// inAScene shares a scene of one line with Home Assistant.
func (h *home) inAScene(line string) {
	h.t.Helper()
	h.settings("scenes/evening", line+"\n")
	h.shared(`{"kind":"tv","name":"den"},{"kind":"scene","name":"evening","tv":"den"}`)
}

// Who has discovery off has no wake packet sent, whoever asks for the TV. Each says why.
func TestWake_NoneWithDiscoveryOff(t *testing.T) {
	const why, atOnce = "TV not woken: discovery is off", "discovery is off ([discovery] disabled, or RIMOKON_NO_DISCOVERY)"
	for _, kind := range []string{"lg", "samsung", "androidtv", "firetv"} {
		t.Run(kind+" by hand", func(t *testing.T) {
			h := asleep(t, kind, discoveryOff)
			r := h.lab.Beam(h.on(), nil, "on")
			nothingSent(t, r)
			if r.Code != 1 || !strings.Contains(r.Err, atOnce) {
				t.Errorf("exit %d, %q %q", r.Code, r.Out, r.Err)
			}
		})
		t.Run(kind+" by a timer", func(t *testing.T) {
			h := asleep(t, kind, discoveryOff)
			h.planned("on")
			r := h.worker(0)
			nothingSent(t, r)
			r.Want(0, "", "")
			if got := h.lastResults(); !slices.Equal(slices.Compact(slices.Clone(got)), []string{why}) {
				t.Errorf("the last result: %q", got)
			}
			if r := h.lab.Beam(h.Home, nil, "schedule", "list"); !strings.Contains(r.Out, why) {
				t.Errorf("schedule list: %q", r.Out)
			}
		})
	}
	t.Run("from the desktop's palette", func(t *testing.T) {
		r := asleep(t, "lg", discoveryOff).fromThePalette(0)
		nothingSent(t, r)
		if r.Code != 1 || r.Out != "" || !strings.Contains(r.Err, atOnce) {
			t.Errorf("exit %d, %q %q", r.Code, r.Out, r.Err)
		}
	})
	t.Run("from Home Assistant", func(t *testing.T) {
		h := asleep(t, "lg", discoveryOff)
		h.shared(`{"kind":"tv","name":"den"}`)
		h.uses("power", "ON", 0).
			WantMatch(0, "", `(rimokon|beam): mqtt: connected, sharing den\n(rimokon|beam): mqtt: `+why+`: den power\n`)
	})
	t.Run("from a scene of Home Assistant's", func(t *testing.T) {
		h := asleep(t, "lg", discoveryOff)
		h.inAScene("on")
		h.uses("activate", "PRESS", 0).
			WantMatch(0, "", `(rimokon|beam): mqtt: connected, sharing den, evening\n(rimokon|beam): mqtt: `+why+`: evening activate\n`)
	})
}

func nothingSent(t *testing.T, r *contract.LabResult) {
	t.Helper()
	if r.UDPSent != 0 {
		t.Errorf("sent %d packets", r.UDPSent)
	}
}

// Nobody may be looking: what else a scene of Home Assistant's does with a TV that's off doesn't turn it on, though
// the same turns it on for somebody at the computer.
func TestWake_OnlyForOn(t *testing.T) {
	const clip = "[show.clip]\nservice = 'YouTube'\nid = 'dQw4w9WgXcQ'\n"
	for _, kind := range []string{"lg", "samsung"} {
		t.Run(kind, func(t *testing.T) {
			h := asleep(t, kind, clip)
			h.inAScene("show clip")
			h.uses("activate", "PRESS", 0).
				WantMatch(0, "", `(rimokon|beam): mqtt: connected, sharing den, evening\n(rimokon|beam): mqtt: refused command: evening activate\n`)
		})
	}
}
