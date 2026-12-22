// Package flagdtest is a fake flagd for tests: the two RPCs the RPC resolver uses
// (EventStream and ResolveBoolean) over cleartext HTTP/2, which can also hang or stop.
package flagdtest

import (
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"testing"
)

const service = "/flagd.evaluation.v2.Service/"

// Server serves every boolean flag as off until Set turns it on.
type Server struct {
	t    testing.TB
	addr string

	mu   sync.Mutex
	on   map[string]bool
	hung chan struct{} // non-nil while hung; closed by Resume
	held int           // requests received while hung
	http *http.Server
}

// New starts a Server on a free loopback port and stops it when the test ends.
func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{t: t, addr: "127.0.0.1:0", on: map[string]bool{}}
	s.Start()
	t.Cleanup(func() {
		s.Stop()
		s.Resume()
	})
	return s
}

// Port is the listening port; it stays the same across Stop and Start.
func (s *Server) Port() uint16 {
	s.mu.Lock()
	defer s.mu.Unlock()
	ap, err := netip.ParseAddrPort(s.addr)
	if err != nil {
		s.t.Fatalf("fake flagd address: %v", err)
	}
	return ap.Port()
}

// Set turns a flag on or off.
func (s *Server) Set(key string, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.on[key] = on
}

// Hang keeps accepting connections and requests but answers none, like a paused flagd.
func (s *Server) Hang() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hung == nil {
		s.hung = make(chan struct{})
	}
}

// Held is the number of requests received while hung.
func (s *Server) Held() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.held
}

// Resume answers again, including requests still waiting.
func (s *Server) Resume() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hung != nil {
		close(s.hung)
		s.hung = nil
	}
}

// Stop closes the listener and every connection.
func (s *Server) Stop() {
	s.mu.Lock()
	srv := s.http
	s.mu.Unlock()
	_ = srv.Close()
}

// Start listens again on the same address after Stop.
func (s *Server) Start() {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	l, err := net.Listen("tcp", s.addr)
	if err != nil {
		s.t.Fatalf("fake flagd listen: %v", err)
	}
	s.addr = l.Addr().String()
	p := new(http.Protocols)
	p.SetUnencryptedHTTP2(true)
	s.http = &http.Server{Handler: s, Protocols: p}
	go func(srv *http.Server) { _ = srv.Serve(l) }(s.http)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Both requests are one short gRPC frame; the client closes its side after sending it.
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return
	}
	s.mu.Lock()
	hung := s.hung
	if hung != nil {
		s.held++
	}
	s.mu.Unlock()
	if hung != nil {
		select {
		case <-hung:
		case <-r.Context().Done():
			return
		}
	}
	w.Header().Set("Content-Type", "application/grpc+proto")
	switch r.URL.Path {
	case service + "EventStream":
		writeFrame(w, stringField(nil, 1, "provider_ready"))
		<-r.Context().Done() // the stream stays open, also while hung
	case service + "ResolveBoolean":
		// ResolveBooleanRequest.flag_key is field 1, the first field on the wire.
		var key string
		if len(body) > 7 && body[5] == 0x0a {
			if n, used := binary.Uvarint(body[6:]); used > 0 && 6+used+int(n) <= len(body) {
				key = string(body[6+used : 6+used+int(n)])
			}
		}
		s.mu.Lock()
		on := s.on[key]
		s.mu.Unlock()
		value, variant := byte(0), "off"
		if on {
			value, variant = 1, "on"
		}
		// ResolveBooleanResponse: value=1, reason=2, variant=3. STATIC is what the library caches.
		msg := []byte{0x08, value}
		msg = stringField(msg, 2, "STATIC")
		writeFrame(w, stringField(msg, 3, variant))
		w.Header().Set(http.TrailerPrefix+"Grpc-Status", "0")
	default:
		w.Header().Set("Grpc-Status", "12") // unimplemented
	}
}

// stringField appends a protobuf string field shorter than 128 bytes.
func stringField(b []byte, num int, v string) []byte {
	return append(append(b, byte(num<<3|2), byte(len(v))), v...)
}

func writeFrame(w http.ResponseWriter, msg []byte) {
	head := []byte{0, 0, 0, 0, 0}
	binary.BigEndian.PutUint32(head[1:], uint32(len(msg)))
	_, _ = w.Write(append(head, msg...))
	_ = http.NewResponseController(w).Flush()
}
