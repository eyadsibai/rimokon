package follow

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/netip"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/discover"
	"github.com/eyadsibai/rimokon/core/internal/shared/rimokonlog"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
)

// Known follows a device that's never paired, as a Cast device or a speaker, so that it shows no key or
// certificate. What it has is an id of its own, which it tells anybody who asks, and its MAC address. It's
// used at another address only when both are there, the MAC address by the neighbour table's word: anything
// on the network can say the id.
//
// They're saved the first time a command finds the device at its address, and by setup.
//
// A receiver that gives no id at all (ByMAC) is known by its MAC address alone: it's the one on this computer's
// own word. A Roku's is in its settings (MAC), and the Roku itself gives it as well.
type Known struct {
	Kind, Name string
	Host       string // the address saved
	Port       int    // one it always listens on, 0 for none: it's there then once it has said its id
	// ID asks the device at host for its id ("" for one that has none, or Stranger): false when it doesn't answer
	ID    func(ctx context.Context, host string) (id string, said bool)
	Again func(ctx context.Context, is func(ctx context.Context, host string) bool) string
	MAC   string // its MAC address by its settings, which ID gives for it too: nothing is saved here then
	ByMAC bool   // ID is nil
	// Knock is whether anything takes a connection at host, when the driver has to see to that itself
	Knock func(ctx context.Context, host string) bool
	// Save saves its new address: whether it did
	Save    func(from, to string) bool
	Another error // ErrAnother in the words for this kind

	said   sync.Map // the ids that devices gave to a knock, by address, until they're used (Port 0)
	mu     sync.Mutex
	moved  string    // where it was found instead of Host, "" while it wasn't
	asked  time.Time // when it was last known to be at its address
	looked time.Time // when it was last looked for
}

// Stranger is what ID gives for a device that says its id only to computers that it has allowed, and hasn't allowed this
// one. The device saved has, so with another MAC address it's another one. With the same it may have forgotten that.
const Stranger = "?"

// They're variables for the tests: the network, how long an answer to who's there holds, how long after a search
// the next may come, and how soon a device is taken for off.
var (
	knock       = discover.Knock
	macOf       = func(host string) string { return discover.MACWithin(host, 200*time.Millisecond) }
	trusted     = 5 * time.Second
	searchEvery = time.Minute
	sayWait     = time.Second // for a device that has no port to knock at
)

const (
	knockWait = 700 * time.Millisecond
	idWait    = 2 * time.Second // for the device to say its id
	slowWait  = 3 * time.Second // for one without a port, as long as a command would wait for it
)

// identity is what a device was known by at the address saved then. At another address, which somebody has
// put in the settings since, it says nothing.
type identity struct {
	Host string `json:"host"`
	MAC  string `json:"mac"`
	ID   string `json:"id"` // "" for a device that gives none: it isn't asked each time
}

// Where is the device's address, asked before anything goes to it: Another when another device is known to be
// there and this one isn't found. With look false, as for a status, it's neither looked for nor learnt.
func (k *Known) Where(ctx context.Context, look bool) (string, error) {
	if !k.canTell() {
		return k.Host, nil
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	defer k.said.Clear()
	h := k.Host
	if k.moved != "" {
		h = k.moved
	}
	if time.Since(k.asked) < trusted {
		return h, nil
	}
	it, known := k.load()
	if !known {
		if look && k.knock(ctx, h, identity{}) {
			k.learn(ctx, h)
			k.asked = time.Now()
		}
		return h, nil
	}
	if it.ID == "" && !k.ByMAC {
		return h, nil
	}
	answers := false
	way := Way{Saved: h, Answers: func() bool {
		// A status, asked for again and again, does without: such a receiver takes one connection at a time
		answers = k.ByMAC && !look || k.knock(ctx, h, it)
		return answers
	}}
	if look && !discover.Off() && (k.looked.IsZero() || time.Since(k.looked) >= searchEvery) {
		way.Find = func(ctx context.Context) string {
			defer func() { k.looked = time.Now() }()
			return k.Again(ctx, func(ctx context.Context, host string) bool {
				// Its answer to the search may have it in the table: another by that isn't even connected to
				mac := macOf(host)
				if k.ByMAC {
					return discover.SameMAC(mac, it.MAC) && k.knock(ctx, host, it)
				}
				if config.NormMAC(mac) != "" && !discover.SameMAC(mac, it.MAC) {
					return false
				}
				return k.knock(ctx, host, it) && discover.SameMAC(macOf(host), it.MAC) && k.idAt(ctx, host) == it.ID
			})
		}
	}
	host := h
	err := way.Use(ctx, func(there string) error {
		host = there
		if there != h {
			k.moved, k.asked = there, time.Now()
			if k.Save(h, there) {
				it.Host = there
				k.save(it)
			}
			return nil
		}
		if !answers {
			return nil // off, or gone: the request that follows says so
		}
		if mac := macOf(h); config.NormMAC(mac) != "" && !discover.SameMAC(mac, it.MAC) {
			if k.ByMAC {
				return k.Another
			}
			if id := k.idAt(ctx, h); id != "" && id != it.ID {
				return k.Another
			}
		}
		if ctx.Err() == nil {
			k.asked = time.Now()
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return host, nil
}

// Moved says whether the device was found at another address than Host.
func (k *Known) Moved() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.moved != ""
}

// Learn saves who is at the address now, whatever was known before: for setup, where the user has said that
// it's the device.
func (k *Known) Learn(ctx context.Context) {
	if !k.canTell() {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	defer k.said.Clear()
	if err := os.Remove(k.file()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		rimokonlog.LogSafe("beam-core", "DEBUG", k.Kind+": couldn't forget which device was at the address", "")
		return
	}
	if k.knock(ctx, k.Host, identity{}) {
		k.learn(ctx, k.Host)
	}
}

// knock says whether anything is at host, where it, as it's known, is looked for.
func (k *Known) knock(ctx context.Context, host string, it identity) bool {
	if k.Knock != nil {
		return k.Knock(ctx, host)
	}
	if k.Port == 0 {
		return k.says(ctx, host, it)
	}
	return knock(host, strconv.Itoa(k.Port), knockWait)
}

// says is knock for a device without a port: it's there once it has said its id. One that hasn't after a second
// counts as off. But a device may take longer to answer a search, and a command would find it all the same: so
// when the neighbour table has something there that isn't known to be it, that's waited for.
func (k *Known) says(ctx context.Context, host string, it identity) bool {
	ctx, cancel := context.WithTimeout(ctx, slowWait)
	defer cancel()
	answer := make(chan string, 1)
	go func() {
		defer close(answer)
		if id, said := k.ID(ctx, host); said && ctx.Err() == nil {
			answer <- id
		}
	}()
	late := time.After(sayWait)
	for {
		select {
		case id, said := <-answer:
			if said {
				k.said.Store(host, id)
			}
			return said
		case <-late:
			if mac := macOf(host); config.NormMAC(mac) == "" || discover.SameMAC(mac, it.MAC) {
				cancel()
			}
		}
	}
}

// ask has the device at host say its id, unless it just did.
func (k *Known) ask(ctx context.Context, host string, wait time.Duration) (id string, said bool) {
	if id, just := k.said.LoadAndDelete(host); just {
		return id.(string), true
	}
	ctx, cancel := route.WithTimeout(ctx, host, wait)
	defer cancel()
	id, said = k.ID(ctx, host)
	return id, said && ctx.Err() == nil
}

// SameCard says whether the device at host has this one's MAC address, and whether that can be told: only once
// it has been asked something (Is), so that the neighbour table has it.
func (k *Known) SameCard(host string) (same, told bool) {
	it, known := k.load()
	mac := macOf(host)
	if !known || config.NormMAC(mac) == "" {
		return false, false
	}
	return discover.SameMAC(mac, it.MAC), true
}

// Is says whether the device answering at host has this one's id, and whether that can be told. Only setup may
// go by that without the MAC address, once the user has said so.
func (k *Known) Is(ctx context.Context, host string) (same, told bool) {
	if !k.canTell() {
		return false, false
	}
	it, known := k.load()
	if known && k.ByMAC {
		return k.SameCard(host)
	}
	if !known || it.ID == "" {
		return false, false
	}
	id := k.idAt(ctx, host)
	if id == Stranger {
		same, told := k.SameCard(host)
		return false, told && !same
	}
	return id == it.ID, id != ""
}

// MACOf is the MAC address of the device of this kind and name, "" unless it's known, at this address.
func MACOf(kind, name, host string) string {
	k := Known{Kind: kind, Name: name, Host: host, ByMAC: device.AboutSpeaker(kind).ByMAC()}
	if it, known := k.load(); known && (it.ID != "" || k.ByMAC) && k.canTell() {
		return it.MAC
	}
	return ""
}

// canTell says whether the device can be known at all: one that's saved, at an address on the network (a
// name leads to it wherever it is).
func (k *Known) canTell() bool {
	ip, err := netip.ParseAddr(k.Host)
	return err == nil && (onLoopback || !ip.IsLoopback()) && config.IsName(k.Name)
}

var onLoopback bool

// OnLoopback has a test's devices known like any other: they're all on loopback addresses.
func OnLoopback(t testing.TB) {
	onLoopback = true
	t.Cleanup(func() { onLoopback = false })
}

// learn saves who is at h, when that can be told.
func (k *Known) learn(ctx context.Context, h string) {
	mac := macOf(h)
	if config.NormMAC(mac) == "" {
		return
	}
	if k.ByMAC {
		k.save(identity{Host: h, MAC: mac})
		return
	}
	if id, said := k.ask(ctx, h, idWait); said && ctx.Err() == nil {
		k.save(identity{Host: h, MAC: mac, ID: id})
	}
}

func (k *Known) idAt(ctx context.Context, host string) string {
	id, said := k.ask(ctx, host, idWait)
	if !said {
		return ""
	}
	return id
}

func (k *Known) file() string { return config.KnownFile(k.Kind, k.Name) }

// load is what was saved for the device at the address in the settings.
func (k *Known) load() (it identity, known bool) {
	if k.MAC != "" {
		return identity{Host: k.Host, MAC: k.MAC, ID: k.MAC}, true
	}
	data, err := os.ReadFile(k.file())
	if err != nil || json.Unmarshal(data, &it) != nil || config.NormMAC(it.MAC) == "" {
		return identity{}, false
	}
	return it, it.Host == k.Host || k.moved != "" && it.Host == k.moved
}

func (k *Known) save(it identity) {
	if k.MAC != "" {
		return
	}
	data, err := json.Marshal(it)
	if err == nil {
		err = config.WritePrivate(k.file(), data)
	}
	if err != nil {
		rimokonlog.LogSafe("beam-core", "DEBUG", k.Kind+": couldn't save which device is at the address", "")
	}
}

// anotherOf is ErrAnother in other words.
type anotherOf struct{ error }

func (anotherOf) Is(target error) bool { return target == ErrAnother }
func (e anotherOf) Unwrap() error      { return e.error }

// AnotherOf is ErrAnother for what ("TV" or "speaker").
func AnotherOf(what string) error {
	return anotherOf{device.Errorf(device.ErrRefused, "another device answers at the "+what+"'s address. Run rimokon setup to confirm the "+what)}
}
