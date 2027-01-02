//go:build linux || darwin

// Package bluez is a stand-in for BlueZ, Linux's Bluetooth service, on a test's own bus (dbustest): an
// adapter, the devices around it, and how they behave. What a device plays on comes and goes in a stand-in
// for the sound server (soundserver), as the real one gives each connected speaker an output. Test-only.
//
// Its methods, errors and their texts are from BlueZ 5.88's manual pages (org.bluez.Adapter, .Device,
// .Agent and .AgentManager) and from the texts in its bluetoothd, read on 2 January 2027; its outputs are
// named as WirePlumber 0.5's monitors/bluez/name-node.lua names them. No real adapter was asked.
package bluez

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dbus"
	"github.com/eyadsibai/rimokon/core/internal/sim/soundserver"
)

// The sound profiles' ids: what a speaker offers, and what a computer does once its sound server takes part.
const (
	AudioSink   = "0000110b-0000-1000-8000-00805f9b34fb"
	AudioSource = "0000110a-0000-1000-8000-00805f9b34fb"
	handsFree   = "0000111e-0000-1000-8000-00805f9b34fb"
)

// The classes of a speaker, a TV and a phone.
const (
	Speaker = 0x240414
	TV      = 0x08043c
	Phone   = 0x5a020c
)

// What a device may ask a computer for, besides the sound: to be its keyboard or mouse.
const (
	HID       = "00001124-0000-1000-8000-00805f9b34fb"
	HIDOverLE = "00001812-0000-1000-8000-00805f9b34fb"
	// BlueZ asks with these for a speaker that connects by itself: its sound, and its buttons
	AdvancedAudio = "0000110d-0000-1000-8000-00805f9b34fb"
	RemoteControl = "0000110e-0000-1000-8000-00805f9b34fb"
)

// Device is one around the adapter, and how it behaves.
type Device struct {
	Address, Name string
	Alias         string // what the person calls it here; "" for its name
	Class         uint32 // 0 for one that's only heard over Low Energy
	UUIDs         []string
	Kept          bool // known to BlueZ before any search
	Paired        bool
	Connected     bool        // with its sound
	Linked        bool        // connected, but not its sound
	Open          func() bool // whether it waits for a connection now: in pairing mode, switched on (nil: it is)

	FoundAfter   time.Duration // into a search
	PairError    string        // the error's name after org.bluez.Error., "" when it takes the pairing
	PIN          string        // an old one's, which it's asked for
	PairWaits    chan struct{} // the pairing waits for this: for somebody to allow it on the TV, say
	ConnectError string        // br-connection-..., "" when it takes the connection
	ConnectFails int           // so many times it doesn't, then it does
	ConnectAfter time.Duration
	ComesBack    bool          // it connects by itself once it's paired, as some speakers do
	AsksFor      []string      // the services that it wants to use as soon as it's paired, which the agent is asked about
	OutputAfter  time.Duration // from the connection until the sound server has its output
	NoOutput     bool          // it never gets one
	Volume       int           // its output's, as it comes; 0 for 100

	Got []string // of AsksFor, what it was given

	searched  bool // a search has found it
	gone      bool // out of reach (Leave)
	stopWait  chan struct{}
	plugged   bool
	wasPaired bool
}

// Output is the name of the sound server's output for it.
func (d *Device) Output() string {
	return "bluez_output." + strings.ReplaceAll(d.Address, ":", "_") + ".1"
}

func (d *Device) path() dbus.ObjectPath {
	return dbus.ObjectPath(string(hci) + "/dev_" + strings.ReplaceAll(d.Address, ":", "_"))
}

func (d *Device) open() bool { return !d.gone && (d.Open == nil || d.Open()) }

// Options are the adapter and what's around it.
type Options struct {
	NoAdapter bool
	Off       bool
	Blocked   bool // off, by rfkill
	NoSound   bool // the sound server doesn't take part in Bluetooth
	Devices   []Device
	Sound     *soundserver.Server
}

// Sim is a running stand-in.
type Sim struct {
	conn  *dbus.Conn
	sound *soundserver.Server

	mu       sync.Mutex
	opts     Options
	devices  []*Device
	searches map[string]*search // by who asked
	filters  map[string]string  // the transport that each wants searched
	agents   map[string]agent
	log      []string
}

type search struct {
	since     time.Time
	transport string
}

type agent struct {
	path       dbus.ObjectPath
	capability string
}

const (
	service = "org.bluez"
	hci     = dbus.ObjectPath("/org/bluez/hci0")
)

// Start puts one on the bus at address.
func Start(address string, opts Options) (*Sim, error) {
	conn, err := dbus.Dial(address)
	if err != nil {
		return nil, err
	}
	s := &Sim{conn: conn, sound: opts.Sound, opts: opts, searches: map[string]*search{}, filters: map[string]string{}, agents: map[string]agent{}}
	for _, d := range opts.Devices {
		if d.wasPaired = d.Paired; d.Connected {
			d.Linked = true
		}
		s.devices = append(s.devices, &d)
		s.plug(&d)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn.Handle(s.handle)
	err = conn.AddMatch(ctx, "type='signal',sender='org.freedesktop.DBus',member='NameOwnerChanged',arg2=''")
	if err == nil {
		_, err = conn.RequestName(ctx, service, dbus.NameDoNotQueue)
	}
	if err != nil {
		conn.Close()
		return nil, err
	}
	return s, nil
}

// Close takes it off the bus, as a service that's stopped is.
func (s *Sim) Close() { s.conn.Close() }

// ---------- for the tests ----------

// Device is the device of this address as it is now.
func (s *Sim) Device(address string) Device {
	s.mu.Lock()
	defer s.mu.Unlock()
	return *s.at(address)
}

// Linked are the addresses of the devices that are connected now.
func (s *Sim) Linked() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var all []string
	for _, d := range s.devices {
		if d.Linked {
			all = append(all, d.Address)
		}
	}
	return all
}

// Change changes how a device behaves from now on.
func (s *Sim) Change(address string, change func(*Device)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(s.at(address))
}

// Leave takes a device out of reach: it's switched off, or carried away.
func (s *Sim) Leave(address string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.at(address)
	d.gone = true
	s.drop(d)
}

// Return has it in reach again.
func (s *Sim) Return(address string) { s.Change(address, func(d *Device) { d.gone = false }) }

// Reconnect connects a device with its sound, as BlueZ does by itself with one that was lost.
func (s *Sim) Reconnect(address string) { s.Change(address, s.linkSound) }

// Power switches the adapter: off, nothing stays connected.
func (s *Sim) Power(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.opts.Off = !on; !on {
		for _, d := range s.devices {
			s.drop(d)
		}
		clear(s.searches)
	}
}

// Log is what was asked to change, in order: the method, and the device's address.
func (s *Sim) Log() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.log)
}

// Searching says whether anybody has a search going.
func (s *Sim) Searching() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.searches) > 0
}

// Agents is how many programs answer for pairings.
func (s *Sim) Agents() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.agents)
}

// ---------- the devices ----------

// at is the device of this address. The lock is held, here and below.
func (s *Sim) at(address string) *Device {
	for _, d := range s.devices {
		if d.Address == address {
			return d
		}
	}
	panic("bluez: no device " + address)
}

func (s *Sim) byPath(path dbus.ObjectPath) *Device {
	for _, d := range s.devices {
		if d.path() == path && s.listed(d) {
			return d
		}
	}
	return nil
}

// listed is whether BlueZ knows of a device: from before, or since a search found it.
func (s *Sim) listed(d *Device) bool {
	if s.heard(d) {
		d.searched = true
	}
	return d.Kept || d.Paired || d.Linked || d.searched
}

// heard is whether a search hears a device now.
func (s *Sim) heard(d *Device) bool {
	for _, search := range s.searches {
		if d.open() && !d.Linked && time.Since(search.since) >= d.FoundAfter && (d.Class != 0 || search.transport != "bredr") {
			return true
		}
	}
	return false
}

// link has a device connected or not, and says so.
func (s *Sim) link(d *Device, on bool) {
	if d.Linked == on {
		return
	}
	d.Linked = on
	s.conn.Emit(d.path(), "org.freedesktop.DBus.Properties", "PropertiesChanged", "sa{sv}as",
		"org.bluez.Device1", properties{"Connected": {Sig: "b", Value: on}}, []string{})
}

// linkSound connects a device with its sound.
func (s *Sim) linkSound(d *Device) {
	s.link(d, true)
	d.Connected = true
	s.plug(d)
}

// plug gives a connected device its output, after a while.
func (s *Sim) plug(d *Device) {
	if !d.Connected || d.NoOutput || s.sound == nil || d.plugged {
		return
	}
	d.plugged = true
	volume := d.Volume
	if volume == 0 {
		volume = 100
	}
	out := soundserver.Output{Name: d.Output(), Priority: soundserver.Bluetooth, Volume: volume}
	if d.OutputAfter == 0 {
		s.sound.Plug(out)
		return
	}
	time.AfterFunc(d.OutputAfter, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if d.plugged {
			s.sound.Plug(out)
		}
	})
}

func (s *Sim) unplug(d *Device) {
	if d.Connected = false; d.plugged {
		d.plugged = false
		s.sound.Unplug(d.Output())
	}
}

// drop ends a device's connection, and one that's being made.
func (s *Sim) drop(d *Device) {
	s.link(d, false)
	s.unplug(d)
	s.cancel(d)
}

func (s *Sim) cancel(d *Device) {
	if d.stopWait != nil {
		close(d.stopWait)
		d.stopWait = nil
	}
}

// waits is a wait for a device, which cancel ends. after is its length, and until what ends it before.
func (s *Sim) waits(d *Device, after time.Duration, until <-chan struct{}) (done bool) {
	stop := make(chan struct{})
	d.stopWait = stop
	s.mu.Unlock()
	defer s.mu.Lock()
	if until != nil {
		select {
		case <-until:
		case <-stop:
			return false
		}
	}
	select {
	case <-time.After(after):
		return true
	case <-stop:
		return false
	}
}

// ---------- the bus ----------

func (s *Sim) handle(m *dbus.Message) {
	if m.Type == dbus.TypeSignal {
		if gone, _ := m.Body[0].(string); m.Member == "NameOwnerChanged" { // BlueZ lets go of what it had
			s.mu.Lock()
			delete(s.searches, gone)
			delete(s.filters, gone)
			delete(s.agents, gone)
			s.mu.Unlock()
		}
		return
	}
	// Pairing and connecting take their time, and others are answered meanwhile
	go s.answer(m)
}

// fault is one of BlueZ's errors.
type fault struct{ name, text string }

func (s *Sim) answer(m *dbus.Message) {
	s.mu.Lock()
	sig, out, why := s.do(m)
	s.mu.Unlock()
	if why != nil {
		s.conn.ReplyError(m, "org.bluez.Error."+why.name, why.text)
		return
	}
	s.conn.Reply(m, sig, out...)
}

func (s *Sim) do(m *dbus.Message) (dbus.Signature, []any, *fault) {
	switch {
	case m.Interface == "org.freedesktop.DBus.ObjectManager" && m.Member == "GetManagedObjects":
		return "a{oa{sa{sv}}}", []any{s.objects()}, nil
	case m.Interface == "org.bluez.AgentManager1":
		return "", nil, s.agentManager(m)
	case m.Interface == "org.bluez.Adapter1" && m.Path == hci && !s.opts.NoAdapter:
		return "", nil, s.adapter(m)
	case m.Interface == "org.bluez.Device1":
		d := s.byPath(m.Path)
		if d == nil {
			return "", nil, &fault{"DoesNotExist", "Does Not Exist"}
		}
		s.log = append(s.log, m.Member+" "+d.Address)
		if s.off() {
			return "", nil, &fault{"NotReady", "Resource Not Ready"}
		}
		return "", nil, s.device(d, m)
	}
	return "", nil, &fault{"NotSupported", "Operation is not supported"}
}

func (s *Sim) off() bool { return s.opts.Off || s.opts.Blocked }

type properties = map[string]dbus.Variant

func (s *Sim) objects() map[dbus.ObjectPath]map[string]properties {
	all := map[dbus.ObjectPath]map[string]properties{"/org/bluez": {"org.bluez.AgentManager1": {}}}
	if s.opts.NoAdapter {
		return all
	}
	power, uuids := map[bool]string{true: "off", false: "on"}[s.off()], []string{"00001800-0000-1000-8000-00805f9b34fb"}
	if s.opts.Blocked {
		power = "off-blocked"
	}
	if !s.opts.NoSound {
		uuids = append(uuids, AudioSource)
	}
	all[hci] = map[string]properties{"org.bluez.Adapter1": {"Address": {Sig: "s", Value: "02:00:00:00:00:01"}, "Name": {Sig: "s", Value: "computer"},
		"Powered": {Sig: "b", Value: !s.off()}, "PowerState": {Sig: "s", Value: power}, "Discovering": {Sig: "b", Value: len(s.searches) > 0}, "UUIDs": {Sig: "as", Value: uuids}}}
	for _, d := range s.devices {
		if s.listed(d) {
			p := d.properties()
			if s.heard(d) {
				p["RSSI"] = dbus.Variant{Sig: "n", Value: int16(-50)}
			}
			all[d.path()] = map[string]properties{"org.bluez.Device1": p}
		}
	}
	return all
}

func (d *Device) properties() properties {
	alias := d.Alias
	if alias == "" {
		alias = d.Name
	}
	p := properties{"Address": {Sig: "s", Value: d.Address}, "AddressType": {Sig: "s", Value: "public"}, "Alias": {Sig: "s", Value: alias}, "Adapter": {Sig: "o", Value: hci},
		"Paired": {Sig: "b", Value: d.Paired}, "Bonded": {Sig: "b", Value: d.Paired}, "Connected": {Sig: "b", Value: d.Linked}, "Trusted": {Sig: "b", Value: false},
		"Blocked": {Sig: "b", Value: false}, "LegacyPairing": {Sig: "b", Value: d.PIN != ""}}
	if d.Name != "" {
		p["Name"] = dbus.Variant{Sig: "s", Value: d.Name}
	}
	if d.Class != 0 {
		p["Class"] = dbus.Variant{Sig: "u", Value: d.Class}
	} else {
		p["AddressType"] = dbus.Variant{Sig: "s", Value: "random"}
	}
	// What a device offers is asked of it once it's paired, or connected
	uuids := []string{}
	if d.Paired || d.Linked {
		uuids = d.offers()
	}
	p["UUIDs"] = dbus.Variant{Sig: "as", Value: uuids}
	return p
}

func (d *Device) offers() []string {
	if d.UUIDs == nil {
		return []string{AudioSink, handsFree}
	}
	return d.UUIDs
}

func (s *Sim) agentManager(m *dbus.Message) *fault {
	switch m.Member {
	case "RegisterAgent":
		if _, has := s.agents[m.Sender]; has {
			return &fault{"AlreadyExists", "Already Exists"}
		}
		path, _ := m.Body[0].(dbus.ObjectPath)
		capability, _ := m.Body[1].(string)
		s.agents[m.Sender] = agent{path, capability}
	case "UnregisterAgent":
		if _, has := s.agents[m.Sender]; !has {
			return &fault{"DoesNotExist", "Does Not Exist"}
		}
		delete(s.agents, m.Sender)
	default: // above all RequestDefaultAgent, which would take every other program's pairings
		s.log = append(s.log, m.Member)
	}
	return nil
}

func (s *Sim) adapter(m *dbus.Message) *fault {
	s.log = append(s.log, m.Member)
	if s.off() {
		return &fault{"NotReady", "Resource Not Ready"}
	}
	mine := s.searches[m.Sender]
	switch m.Member {
	case "SetDiscoveryFilter":
		filter, _ := m.Body[0].(map[any]any)
		transport, _ := filter["Transport"].(dbus.Variant)
		s.filters[m.Sender], _ = transport.Value.(string)
	case "StartDiscovery":
		if mine != nil {
			return &fault{"InProgress", "Operation already in progress"}
		}
		s.searches[m.Sender] = &search{since: time.Now(), transport: s.filters[m.Sender]}
	case "StopDiscovery":
		if mine == nil {
			return &fault{"Failed", "No discovery started"}
		}
		s.listedNow()
		delete(s.searches, m.Sender)
	default:
		return &fault{"NotSupported", "Operation is not supported"}
	}
	return nil
}

// listedNow notes what the searches have found so far.
func (s *Sim) listedNow() {
	for _, d := range s.devices {
		s.listed(d)
	}
}

func (s *Sim) device(d *Device, m *dbus.Message) *fault {
	switch m.Member {
	case "Pair":
		return s.pair(d, m.Sender)
	case "CancelPairing":
		if d.stopWait == nil {
			return &fault{"DoesNotExist", "Does Not Exist"}
		}
		s.cancel(d)
	case "ConnectProfile":
		if uuid, _ := m.Body[0].(string); uuid != AudioSink {
			return &fault{"InvalidArguments", "Invalid arguments in method call"}
		}
		return s.connect(d)
	case "Disconnect":
		if !d.Linked && d.stopWait == nil {
			return &fault{"NotConnected", "Not Connected"}
		}
		s.drop(d)
	case "DisconnectProfile":
		if !d.Connected {
			return &fault{"NotConnected", "Not Connected"}
		}
		s.unplug(d)
	default: // Connect among them, which would connect every profile
		return &fault{"NotSupported", "Operation is not supported"}
	}
	return nil
}

func (s *Sim) pair(d *Device, sender string) *fault {
	a, asks := s.agents[sender]
	switch {
	case d.Paired:
		return &fault{"AlreadyExists", "Already Exists"}
	case d.stopWait != nil:
		return &fault{"InProgress", "In Progress"}
	case !d.open():
		return &fault{"ConnectionAttemptFailed", "Page Timeout"}
	case !asks:
		return &fault{"AuthenticationFailed", "Authentication Failed"}
	case d.PIN != "":
		if pin := s.pin(d, sender, a); pin != d.PIN {
			return &fault{"AuthenticationFailed", "Authentication Failed"}
		}
	}
	if !s.waits(d, 0, d.PairWaits) {
		return &fault{"AuthenticationCanceled", "Authentication Canceled"}
	}
	d.stopWait = nil
	if d.PairError != "" {
		return &fault{d.PairError, map[string]string{"AuthenticationRejected": "Authentication Rejected", "AuthenticationFailed": "Authentication Failed",
			"AuthenticationTimeout": "Authentication Timeout", "ConnectionAttemptFailed": "Page Timeout"}[d.PairError]}
	}
	for _, uuid := range d.AsksFor {
		if s.allows(d, sender, a, uuid) {
			d.Got = append(d.Got, uuid)
		}
	}
	if d.Paired = true; d.ComesBack {
		go func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.linkSound(d)
		}()
	}
	return nil
}

// pin asks the program that pairs for the device's number.
func (s *Sim) pin(d *Device, sender string, a agent) string {
	s.mu.Unlock()
	defer s.mu.Lock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := s.conn.Call(ctx, sender, a.path, "org.bluez.Agent1", "RequestPinCode", "o", d.path())
	if err != nil || len(out) != 1 {
		return ""
	}
	pin, _ := out[0].(string)
	return pin
}

// allows asks the program that pairs whether the device may use a service of this computer's.
func (s *Sim) allows(d *Device, sender string, a agent, uuid string) bool {
	s.mu.Unlock()
	defer s.mu.Lock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := s.conn.Call(ctx, sender, a.path, "org.bluez.Agent1", "AuthorizeService", "os", d.path(), uuid)
	return err == nil
}

// Ask has the agents asked something about a device, by the agent's method and what goes with it after the
// device, and says what each answered.
func (s *Sim) Ask(address, method string, sig dbus.Signature, args ...any) map[string]error {
	s.mu.Lock()
	agents, path := maps.Clone(s.agents), s.at(address).path()
	s.mu.Unlock()
	said := map[string]error{}
	for who, a := range agents {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_, said[who] = s.conn.Call(ctx, who, a.path, "org.bluez.Agent1", method, "o"+sig, append([]any{path}, args...)...)
		cancel()
	}
	return said
}

func (s *Sim) connect(d *Device) *fault {
	switch {
	case d.Connected:
		return &fault{"AlreadyConnected", "Already Connected"}
	case d.stopWait != nil:
		return &fault{"InProgress", "In Progress"}
	case !slices.Contains(d.offers(), AudioSink):
		return &fault{"NotAvailable", "Operation currently not available"}
	case s.opts.NoSound:
		return &fault{"BREDR.ProfileUnavailable", "br-connection-profile-unavailable"}
	}
	if !s.waits(d, d.ConnectAfter, nil) {
		return &fault{"Failed", "br-connection-canceled"}
	}
	d.stopWait = nil
	if d.ConnectFails > 0 {
		d.ConnectFails--
		return &fault{"Failed", "br-connection-unknown"}
	}
	if !d.open() {
		return &fault{"Failed", "br-connection-page-timeout"}
	}
	if d.ConnectError != "" {
		return &fault{"Failed", d.ConnectError}
	}
	s.linkSound(d)
	return nil
}
