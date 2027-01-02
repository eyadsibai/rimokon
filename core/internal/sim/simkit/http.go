//go:build linux || darwin

package simkit

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

// Route is one path of a simulator's server. A part of Path in braces ("/apps/{name}")
// matches any one part, which the handler gets. No Methods: every method.
type Route struct {
	Methods string // "GET" (and HEAD with it), "POST", ...; "": any
	Path    string
	Handle  func(w http.ResponseWriter, r *http.Request, part string)
}

// Routes maps methods and paths to handlers. A known path with the wrong method
// gets 405 and an Allow header. An unknown path gets 404.
type Routes []Route

func (rs Routes) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var allowed []string
	for _, route := range rs {
		part, ok := route.match(r.URL.EscapedPath())
		if !ok {
			continue
		}
		if route.Methods == "" || route.Methods == r.Method || route.Methods == "GET" && r.Method == "HEAD" {
			route.Handle(w, r, part)
			return
		}
		allowed = append(allowed, route.Methods)
		if route.Methods == "GET" {
			allowed = append(allowed, "HEAD")
		}
	}
	if allowed != nil {
		slices.Sort(allowed)
		w.Header().Set("Allow", strings.Join(allowed, ","))
		Error(w, http.StatusMethodNotAllowed)
		return
	}
	Error(w, http.StatusNotFound)
}

func (route Route) match(path string) (part string, ok bool) {
	want, got := strings.Split(route.Path, "/"), strings.Split(path, "/")
	if len(want) != len(got) {
		return "", false
	}
	for i := range want {
		text, err := url.PathUnescape(got[i])
		if err != nil {
			return "", false
		}
		if strings.HasPrefix(want[i], "{") && text != "" {
			part = text
		} else if want[i] != text {
			return "", false
		}
	}
	return part, true
}

// Reply answers with body, as contentType in UTF-8.
func Reply(w http.ResponseWriter, status int, contentType, body string) {
	w.Header().Set("Content-Type", contentType+"; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	io.WriteString(w, body)
}

// ReplyJSON answers with v (see JSON).
func ReplyJSON(w http.ResponseWriter, status int, v any) {
	Reply(w, status, "application/json", JSON(v))
}

// Error writes the status and its text, for example "404: Not Found".
func Error(w http.ResponseWriter, status int) {
	Reply(w, status, "text/plain", fmt.Sprintf("%d: %s", status, http.StatusText(status)))
}

// ControlRoutes are the endpoints for tests. GET /_sim/state is the simulator's state as JSON;
// POST /_sim/set takes a JSON object, has set apply it, and answers the new state. set's error
// is a 400, and must have changed nothing.
func ControlRoutes(state func() any, set func(changes *jsonv.Object) error) Routes {
	refuse := func(w http.ResponseWriter, why string) {
		ReplyJSON(w, http.StatusBadRequest, Dict("error", why))
	}
	return Routes{
		{"GET", "/_sim/state", func(w http.ResponseWriter, _ *http.Request, _ string) { ReplyJSON(w, 200, state()) }},
		{"POST", "/_sim/set", func(w http.ResponseWriter, r *http.Request, _ string) {
			body, _ := io.ReadAll(r.Body)
			v, err := jsonv.Load(body)
			changes := jsonv.AsObject(v)
			if err != nil || changes == nil {
				refuse(w, "send a JSON object")
				return
			}
			if err := set(changes); err != nil {
				refuse(w, err.Error())
				return
			}
			ReplyJSON(w, 200, state())
		}},
	}
}

// SetBool puts one of /_sim/set's values in to, or says that it's the wrong type.
func SetBool(name string, v any, to *bool) error {
	b, ok := v.(bool)
	if !ok {
		return errors.New(name + " is true or false")
	}
	*to = b
	return nil
}

// SetText is SetBool for a string.
func SetText(name string, v any, to *string) error {
	s, ok := v.(string)
	if !ok {
		return errors.New(name + " is a string")
	}
	*to = s
	return nil
}

// SetInt is SetBool for a whole number.
func SetInt(name string, v any, to *int) error {
	number, _ := v.(jsonv.Number)
	n, err := strconv.Atoi(string(number))
	if err != nil {
		return errors.New(name + " is a whole number")
	}
	*to = n
	return nil
}

// Server is the HTTP servers of one simulator, and the connections on them.
type Server struct {
	mu        sync.Mutex
	closed    bool
	servers   []*http.Server
	listeners []net.Listener    // since the last Stop
	conns     map[net.Conn]bool // taken over from HTTP: the WebSockets
	wg        sync.WaitGroup

	closeWait time.Duration // 0: the constant's
}

// Listen takes a TCP port for Serve. One that was just closed may still be held for a moment, by a
// program that another test is starting, so it waits a little for a port that's taken.
func Listen(host string, port int) (net.Listener, error) {
	return whenFree(func() (net.Listener, error) { return ListenTCP("tcp4", net.JoinHostPort(host, strconv.Itoa(port))) })
}

// Reserve has a TCP port that nobody listens on, as a TV's that has it closed: who connects is refused, and who
// asks for any free port isn't given this one until it's closed. Port 0 is one that's free itself.
func Reserve(host string, port int) (shut io.Closer, at int, err error) {
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return nil, 0, err
	}
	syscall.ForkLock.RLock()
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, 0)
	if err == nil {
		syscall.CloseOnExec(fd)
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, 0, os.NewSyscallError("socket", err)
	}
	shut = os.NewFile(uintptr(fd), "a closed port")
	// Connections that have ended don't hold the port, as with net.Listen
	err = errors.Join(syscall.SetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1),
		syscall.Bind(fd, &syscall.SockaddrInet4{Port: port, Addr: addr.As4()}))
	is, nameErr := syscall.Getsockname(fd)
	if err = errors.Join(err, nameErr); err != nil {
		shut.Close()
		return nil, 0, os.NewSyscallError("bind", err)
	}
	return shut, is.(*syscall.SockaddrInet4).Port, nil
}

// ListenPacket takes a UDP port, and waits for it in the same way.
func ListenPacket(host string, port int) (net.PacketConn, error) {
	return whenFree(func() (net.PacketConn, error) {
		return net.ListenPacket("udp4", net.JoinHostPort(host, strconv.Itoa(port)))
	})
}

func whenFree[L any](listen func() (L, error)) (L, error) {
	for end := time.Now().Add(listenWait); ; time.Sleep(5 * time.Millisecond) {
		l, err := listen()
		if !errors.Is(err, syscall.EADDRINUSE) || time.Now().After(end) {
			return l, err
		}
	}
}

// ListenTCP is net.Listen without MPTCP, which Go asks for by itself: Deafen takes only TCP.
func ListenTCP(network, address string) (net.Listener, error) {
	var tcp net.ListenConfig
	tcp.SetMultipathTCP(false)
	return tcp.Listen(context.Background(), network, address)
}

const listenWait = 300 * time.Millisecond

// Serve serves routes on l, over TLS when cert isn't nil.
func (s *Server) Serve(l net.Listener, cert *tls.Certificate, routes Routes) {
	s.ServeHandler(l, cert, routes)
}

// ServeHandler lets a simulator handle every path, including its own error replies.
func (s *Server) ServeHandler(l net.Listener, cert *tls.Certificate, h http.Handler) {
	s.mu.Lock()
	s.listeners = append(s.listeners, l)
	s.mu.Unlock()
	if cert != nil {
		// Our own TLS listener, not ServeTLS: that would offer HTTP/2, which these TVs don't
		l = tls.NewListener(l, &tls.Config{Certificates: []tls.Certificate{*cert}})
	}
	srv := &http.Server{ErrorLog: log.New(io.Discard, "", 0),
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if s.begin() {
				defer s.wg.Done()
				h.ServeHTTP(w, r)
			}
		})}
	s.mu.Lock()
	s.servers = append(s.servers, srv)
	s.mu.Unlock()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		srv.Serve(l)
	}()
}

// begin counts a request in, unless the server is closing.
func (s *Server) begin() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.wg.Add(1)
	}
	return !s.closed
}

// Hijack takes a connection over from HTTP; Close ends it, and so must the caller, with end.
func (s *Server) Hijack(w http.ResponseWriter) (conn net.Conn, buffered io.Reader, end func(), err error) {
	conn, brw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return nil, nil, nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		conn.Close()
		return nil, nil, nil, errors.New("the simulator is closing")
	}
	if s.conns == nil {
		s.conns = map[net.Conn]bool{}
	}
	s.conns[conn] = true
	return conn, brw.Reader, func() {
		conn.Close()
		s.mu.Lock()
		delete(s.conns, conn)
		s.mu.Unlock()
	}, nil
}

// Stop stops listening, and ends the connections nothing is under way on. The ports are free
// once it returns, for another Serve.
func (s *Server) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.listeners {
		l.Close()
	}
	s.listeners = nil
	now, cancel := context.WithCancel(context.Background())
	cancel()
	for _, srv := range s.servers {
		srv.Shutdown(now)
	}
}

// Close ends every listener and connection, and waits for what was serving them.
func (s *Server) Close() {
	s.mu.Lock()
	s.closed = true
	for c := range s.conns {
		c.Close()
	}
	servers := s.servers
	s.mu.Unlock()
	for _, srv := range servers {
		srv.Close()
	}
	s.wg.Wait()
}
