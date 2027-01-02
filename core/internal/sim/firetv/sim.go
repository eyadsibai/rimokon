//go:build linux || darwin

// Package firetv is a loopback-only simulated Fire TV's adbd endpoint. It models
// the legacy TCP authorization prompt and a small, non-interactive shell. It
// never runs a host shell, discovers a device, or launches a real application.
package firetv

import (
	"crypto/rsa"
	"fmt"
	"net"
	"slices"
	"strconv"
	"sync"

	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

const (
	launcher   = "com.amazon.tv.launcher"
	youtubeApp = "com.amazon.firetv.youtube"
	maxVolume  = 30 // fixture's media stream range, not a promise about Fire OS hardware
	maxClients = 16
)

// Options controls the listening endpoint and whether a newly shown key is
// immediately accepted. Port zero binds an available port without a rebind.
type Options struct {
	Host         string
	Port         int
	AllowPairing bool
}

// State is a snapshot of the simulated device's observable effects.
type State struct {
	Power         bool
	Volume        int
	Muted         bool
	App           string
	Text          string
	VideoURL      string
	Keys          []int
	Launches      []string
	Prompts       int
	Paired        int
	Authenticated int
	Commands      int
	Open          int
}

type Sim struct {
	listener     net.Listener
	mu           sync.Mutex
	authMu       sync.Mutex // serializes successful CNXN and saved-key verification
	st           State
	conns        map[net.Conn]bool
	trusted      []*rsa.PublicKey
	allowPairing bool
	done         chan struct{}
	closeOnce    sync.Once
	wg           sync.WaitGroup
}

func Start(opts Options) (*Sim, error) {
	if opts.Host == "" {
		opts.Host = "127.0.0.1"
	}
	if err := simkit.CheckHost(opts.Host, false); err != nil {
		return nil, err
	}
	if opts.Port < 0 || opts.Port > 65535 {
		return nil, fmt.Errorf("invalid ADB simulator port")
	}
	listener, err := net.Listen("tcp4", net.JoinHostPort(opts.Host, strconv.Itoa(opts.Port)))
	if err != nil {
		return nil, err
	}
	s := &Sim{listener: listener, st: State{Power: true, Volume: 15, App: launcher}, conns: map[net.Conn]bool{}, allowPairing: opts.AllowPairing, done: make(chan struct{})}
	s.wg.Add(1)
	go s.accept()
	return s, nil
}

func (s *Sim) Addr() string { return s.listener.Addr().String() }
func (s *Sim) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.st
	st.Keys = slices.Clone(st.Keys)
	st.Launches = slices.Clone(st.Launches)
	return st
}

// SetPairingAllowed controls whether an on-screen prompt can be accepted.
// When disabled, pending clients wait for approval or time out. Known clients
// must still prove possession of their saved key on every link.
func (s *Sim) SetPairingAllowed(allow bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.allowPairing = allow
}

func (s *Sim) accept() {
	defer s.wg.Done()
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		select {
		case <-s.done:
			s.mu.Unlock()
			conn.Close()
			return
		default:
		}
		if len(s.conns) >= maxClients {
			s.mu.Unlock()
			conn.Close()
			continue
		}
		s.conns[conn] = true
		s.st.Open++
		s.wg.Add(1)
		s.mu.Unlock()
		go func() {
			defer s.wg.Done()
			defer conn.Close()
			defer func() { s.mu.Lock(); delete(s.conns, conn); s.st.Open--; s.mu.Unlock() }()
			s.serve(conn)
		}()
	}
}

func (s *Sim) Close() {
	s.closeOnce.Do(func() {
		close(s.done)
		s.listener.Close()
		s.mu.Lock()
		for conn := range s.conns {
			conn.Close()
		}
		s.mu.Unlock()
		s.wg.Wait()
	})
}
