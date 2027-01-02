package bluetooth

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dbus"
)

// BlueZ, Linux's Bluetooth service, as its manual pages have it (org.bluez.Adapter, .Device, .Agent and
// .AgentManager, read for 5.88).
const (
	service     = "org.bluez"
	rootPath    = dbus.ObjectPath("/org/bluez")
	adapterType = service + ".Adapter1"
	deviceType  = service + ".Device1"
	agentType   = service + ".Agent1"
	managerType = service + ".AgentManager1"
)

// The ids of a speaker's part in sound over Bluetooth, and of a computer's, which its sound server takes.
const (
	audioSink   = "0000110b-0000-1000-8000-00805f9b34fb"
	audioSource = "0000110a-0000-1000-8000-00805f9b34fb"
)

// Lack is what this computer hasn't, or hasn't switched on, and what to do about it ("" for nothing).
type Lack struct{ What, Fix string }

func (l *Lack) Error() string {
	if l.Fix == "" {
		return l.What
	}
	return l.What + "; " + l.Fix
}

// Why this computer's sound can't go over Bluetooth.
var (
	ErrNoService = &Lack{"this computer's Bluetooth service (BlueZ) isn't running", "start it with: sudo systemctl start bluetooth"}
	ErrNoAdapter = &Lack{"this computer has no Bluetooth adapter", ""}
	ErrOff       = &Lack{"Bluetooth is off on this computer", "turn it on, then try again"}
	ErrBlocked   = &Lack{"Bluetooth is blocked on this computer", "allow it with: rfkill unblock bluetooth"}
	ErrNoSound   = &Lack{"this computer's sound server takes no part in Bluetooth", "with PipeWire it needs WirePlumber and PipeWire's Bluetooth plugin, with PulseAudio its Bluetooth module"}
	ErrNoServer  = &Lack{"no sound server answers (pactl)", "this needs PipeWire or PulseAudio, and the pactl program"}
)

// callWait is how long BlueZ may take for a question or a change that asks nothing of a device.
const callWait = 5 * time.Second

// radio is this computer's Bluetooth: BlueZ, through one adapter.
type radio struct {
	bus     *dbus.Conn
	owner   string // BlueZ's own name on the bus: nobody else's questions are answered
	adapter adapter
	lost    chan struct{} // has one when the device that's watched has gone
	slept   func()        // the computer is about to sleep

	mu      sync.Mutex
	pairing dbus.ObjectPath // the device that the agent answers for, "" for none
	watched dbus.ObjectPath
}

type adapter struct {
	path    dbus.ObjectPath
	powered bool
	blocked bool
	plays   bool // the sound server takes part
	knows   bool // it's paired with the device that's meant
}

// device is one that BlueZ knows, or that a search has found.
type device struct {
	path          dbus.ObjectPath
	address       string
	alias, name   string // what it's called here, and what it calls itself
	class         uint32
	offers        []string
	paired, near  bool // near: a search hears it now
	connected     bool
	lowEnergyOnly bool // it's only been heard over Low Energy, which has none of this sound
}

// Check is what Bluetooth lacks on this computer for sending its sound, nil for nothing. It changes
// nothing, and starts no service.
func Check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, callWait)
	defer cancel()
	bus, err := dbus.System()
	if err != nil {
		return ErrNoService
	}
	defer bus.Close()
	if owner, err := bus.NameOwner(ctx, service); err != nil || owner == "" {
		return ErrNoService
	}
	r := &radio{bus: bus}
	if err := r.pickAdapter(ctx, ""); err != nil {
		return err
	}
	if !r.adapter.plays {
		return ErrNoSound
	}
	return nil
}

// Ready is why this computer's sound can't go anywhere over Bluetooth now, nil for no reason. It changes
// nothing. ErrNoSound may be over in a moment, when the sound server has only just started: Start waits for it.
func Ready(ctx context.Context, s Sound) error {
	err := Check(ctx)
	if err != nil && err != ErrNoSound {
		return err
	}
	if _, err := soundNow(ctx, s); err != nil {
		return err
	}
	return err
}

// openRadio is this computer's Bluetooth, switched on, with the adapter that knows the device of this name.
// slept is called when the computer is about to sleep. Close ends it.
func openRadio(ctx context.Context, name string, slept func()) (*radio, error) {
	ctx, cancel := context.WithTimeout(ctx, callWait)
	defer cancel()
	bus, err := dbus.System()
	if err != nil {
		return nil, ErrNoService
	}
	r := &radio{bus: bus, lost: make(chan struct{}, 1), slept: slept}
	bus.Handle(r.handle)
	if err = r.pickAdapter(ctx, name); err == nil {
		r.owner, err = bus.NameOwner(ctx, service)
	}
	if err != nil {
		bus.Close()
		return nil, err
	}
	r.sleeps(ctx)
	return r, nil
}

func (r *radio) Close() { r.bus.Close() }

// pickAdapter takes an adapter that's switched on; of several, one that the sound server uses, and that
// knows the device.
func (r *radio) pickAdapter(ctx context.Context, name string) error {
	objects, err := r.objects(ctx)
	if err != nil {
		return ErrNoService
	}
	var all []adapter
	for path, types := range objects {
		if p, is := types[adapterType]; is {
			paired := slices.DeleteFunc(devicesOf(objects, path), func(d device) bool { return !d.paired })
			all = append(all, adapter{path, p.is("Powered"), p.text("PowerState") == "off-blocked", slices.Contains(p.texts("UUIDs"), audioSource), len(named(paired, name)) > 0})
		}
	}
	if len(all) == 0 {
		return ErrNoAdapter
	}
	slices.SortFunc(all, func(a, b adapter) int {
		for _, better := range [][2]bool{{a.powered, b.powered}, {a.plays, b.plays}, {a.knows, b.knows}} {
			switch better {
			case [2]bool{true, false}:
				return -1
			case [2]bool{false, true}:
				return 1
			}
		}
		return strings.Compare(string(a.path), string(b.path))
	})
	switch r.adapter = all[0]; {
	case r.adapter.powered:
		return nil
	case r.adapter.blocked:
		return ErrBlocked
	}
	return ErrOff
}

// takesSound waits a moment for the sound server to take part, as it may just have started.
func (r *radio) takesSound(ctx context.Context, p pace) error {
	for end := time.Now().Add(p.sound); !r.adapter.plays; {
		if time.Now().After(end) {
			return ErrNoSound
		}
		if !pause(ctx, p.look) {
			return ctx.Err()
		}
		if err := r.pickAdapter(ctx, ""); err != nil {
			return err
		}
	}
	return nil
}

// properties are an object's, of one type.
type properties map[any]any

func (p properties) value(name string) any {
	v, _ := p[name].(dbus.Variant)
	return v.Value
}

func (p properties) text(name string) string { s, _ := p.value(name).(string); return s }
func (p properties) is(name string) bool     { b, _ := p.value(name).(bool); return b }

func (p properties) texts(name string) []string {
	list, _ := p.value(name).([]any)
	var all []string
	for _, v := range list {
		if s, ok := v.(string); ok {
			all = append(all, s)
		}
	}
	return all
}

// objects are all that BlueZ has: its adapters, and the devices that each of them knows.
type objects map[dbus.ObjectPath]map[string]properties

func (r *radio) objects(ctx context.Context) (objects, error) {
	ctx, cancel := context.WithTimeout(ctx, callWait)
	defer cancel()
	out, err := r.bus.Call(ctx, service, "/", "org.freedesktop.DBus.ObjectManager", "GetManagedObjects", "")
	if err != nil {
		return nil, fmt.Errorf("asking this computer's Bluetooth service for its devices: %w", err)
	}
	all := objects{}
	if len(out) != 1 {
		return all, nil
	}
	said, _ := out[0].(map[any]any)
	for path, types := range said {
		path, _ := path.(dbus.ObjectPath)
		all[path] = map[string]properties{}
		types, _ := types.(map[any]any)
		for name, p := range types {
			name, _ := name.(string)
			p, _ := p.(map[any]any)
			all[path][name] = p
		}
	}
	return all, nil
}

// devicesOf are those that an adapter knows, in the order of their addresses.
func devicesOf(all objects, adapter dbus.ObjectPath) []device {
	var found []device
	for path, types := range all {
		p, is := types[deviceType]
		if !is || !strings.HasPrefix(string(path), string(adapter)+"/") {
			continue
		}
		class, _ := p.value("Class").(uint32)
		_, near := p.value("RSSI").(int16)
		d := device{path: path, address: p.text("Address"), alias: p.text("Alias"), name: p.text("Name"), class: class, offers: p.texts("UUIDs"),
			paired: p.is("Paired"), near: near, connected: p.is("Connected")}
		d.lowEnergyOnly = p.text("AddressType") == "random" || class == 0 && !d.paired && !slices.Contains(d.offers, audioSink)
		found = append(found, d)
	}
	slices.SortFunc(found, func(a, b device) int { return strings.Compare(a.address, b.address) })
	return found
}

func (r *radio) devices(ctx context.Context) ([]device, error) {
	all, err := r.objects(ctx)
	return devicesOf(all, r.adapter.path), err
}

// now is the device as it is now; known is false when BlueZ doesn't have it any more.
func (r *radio) now(ctx context.Context, d device) (_ device, known bool, err error) {
	all, err := r.devices(ctx)
	if at := slices.IndexFunc(all, func(x device) bool { return x.path == d.path }); at >= 0 {
		return all[at], true, nil
	}
	return d, false, err
}

// gone is whether a device isn't connected any more, as far as BlueZ answers.
func (r *radio) gone(ctx context.Context, d device) bool {
	now, known, err := r.now(ctx, d)
	return err == nil && (!known || !now.connected)
}

// tell has a device, or the adapter, do something.
func (r *radio) tell(ctx context.Context, path dbus.ObjectPath, kind, method string, sig dbus.Signature, args ...any) error {
	_, err := r.bus.Call(ctx, service, path, kind, method, sig, args...)
	return err
}

// shortly is tell for what asks nothing of a device that's far away.
func (r *radio) shortly(ctx context.Context, path dbus.ObjectPath, kind, method string, sig dbus.Signature, args ...any) error {
	ctx, cancel := context.WithTimeout(ctx, callWait)
	defer cancel()
	return r.tell(ctx, path, kind, method, sig, args...)
}

// is says whether err is one of BlueZ's errors, by its name after org.bluez.Error.
func is(err error, names ...string) bool {
	var e *dbus.Error
	return errors.As(err, &e) && slices.Contains(names, strings.TrimPrefix(e.Name, service+".Error."))
}

// says is whether err is BlueZ's, with one of these texts in it.
func says(err error, texts ...string) bool {
	var e *dbus.Error
	return errors.As(err, &e) && slices.ContainsFunc(texts, func(t string) bool { return strings.Contains(e.Message, t) })
}

// watch has the radio tell, over lost, when a device's connection ends.
func (r *radio) watch(ctx context.Context, d device) error {
	r.mu.Lock()
	r.watched = d.path
	r.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, callWait)
	defer cancel()
	return r.bus.AddMatch(ctx, "type='signal',sender='"+service+"',interface='org.freedesktop.DBus.Properties',member='PropertiesChanged',path='"+string(d.path)+"'")
}

// handle has what BlueZ asks (the agent's), and what it and logind say.
func (r *radio) handle(m *dbus.Message) {
	r.mu.Lock()
	pairing, watched := r.pairing, r.watched
	r.mu.Unlock()
	switch {
	case m.Type == dbus.TypeCall:
		r.answer(pairing, m)
	case m.Member == "PrepareForSleep" && m.Path == loginPath:
		if len(m.Body) == 1 && m.Body[0] == any(true) {
			r.slept()
		}
	case m.Member == "PropertiesChanged" && m.Path == watched && len(m.Body) > 1 && m.Body[0] == any(deviceType):
		changed, _ := m.Body[1].(map[any]any)
		if v, said := changed["Connected"].(dbus.Variant); said && v.Value == any(false) {
			select {
			case r.lost <- struct{}{}:
			default:
			}
		}
	}
}
