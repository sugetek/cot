// Package remote carries runner.Runner between cotd and a cot-runner on
// another machine (Milestone 5).
//
// The runner serves HTTP on its tailnet address; cotd connects to it with
// the secret that the runner got when it joined. Plain calls are JSON:
// POST /v1/call/<Method> with the arguments after the context as a JSON
// array, answered by the results before the error. Attach and DialAgent
// upgrade the connection to a stream, and GET /v1/events streams what the
// runner reports on its own, such as blocked hosts.
package remote

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/sugetek/cot/internal/harness"
	"github.com/sugetek/cot/internal/ident"
	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/runner"
)

// Event is something a runner reports without being asked.
type Event struct {
	Type string `json:"type"` // hello, egress_denied
	Ref  string `json:"ref,omitempty"`
	Host string `json:"host,omitempty"`
	// Boot names this run of the server, in hello: when it changes, the
	// runner restarted and lost what it kept in memory.
	Boot string `json:"boot,omitempty"`
}

var boot = ident.Random(8)

// errorBody is a failed call. Kind keeps the errors that cotd tells apart.
type errorBody struct {
	Error string            `json:"error"`
	Kind  string            `json:"kind,omitempty"` // not_found | not_exist | scan
	Scan  *runner.ScanError `json:"scan,omitempty"`
}

// Server serves a runner to cotd.
type Server struct {
	R      runner.Runner
	Secret string
	Log    *slog.Logger
	// Harnesses resolves harnesses by ID: cotd sends IDs only, so that the
	// runner uses its own definitions.
	Harnesses harness.Registry
	// Version is the runner's release.
	Version string
	// Update installs a newer release, which restarts the runner. Nil if
	// this one cannot.
	Update func(ctx context.Context, version string) error

	mu   sync.Mutex
	subs map[chan Event]struct{}
}

// Publish sends an event to cotd, if it listens.
func (s *Server) Publish(ev Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch := range s.subs {
		select {
		case ch <- ev:
		default: // cotd is slow; the event is not worth blocking for
		}
	}
}

// Handler returns the runner's API.
func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("POST /v1/call/{method}", s.call)
	m.HandleFunc("POST /v1/update", s.update)
	m.HandleFunc("POST /v1/attach", s.attach)
	m.HandleFunc("POST /v1/agent", s.agent)
	m.HandleFunc("GET /v1/events", s.events)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || s.Secret == "" || subtle.ConstantTimeCompare([]byte(got), []byte(s.Secret)) != 1 {
			http.Error(w, "this runner answers only its cotd", http.StatusUnauthorized)
			return
		}
		m.ServeHTTP(w, r)
	})
}

// updateReq asks for a release to be installed.
type updateReq struct {
	Version string `json:"version"`
}

func (s *Server) update(w http.ResponseWriter, r *http.Request) {
	var req updateReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&req); err != nil {
		http.Error(w, "bad arguments: "+err.Error(), http.StatusBadRequest)
		return
	}
	if s.Update == nil {
		writeError(w, errors.New("this runner cannot update itself"))
		return
	}
	if err := s.Update(context.WithoutCancel(r.Context()), req.Version); err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, "[]")
}

// streamed methods have their own routes; the rest are plain calls.
var streamed = map[string]bool{"Attach": true, "DialAgent": true}

var (
	ctxType = reflect.TypeFor[context.Context]()
	errType = reflect.TypeFor[error]()
)

func (s *Server) call(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("method")
	m := reflect.ValueOf(s.R).MethodByName(name)
	// Only the methods of runner.Runner, whatever else R has.
	if _, ok := reflect.TypeFor[runner.Runner]().MethodByName(name); streamed[name] || !ok || !m.IsValid() {
		http.Error(w, "no such call", http.StatusNotFound)
		return
	}
	t := m.Type()
	var raw []json.RawMessage
	if err := json.NewDecoder(io.LimitReader(r.Body, 128<<20)).Decode(&raw); err != nil {
		http.Error(w, "bad arguments: "+err.Error(), http.StatusBadRequest)
		return
	}
	if t.NumIn() < 1 || t.In(0) != ctxType || len(raw) != t.NumIn()-1 {
		http.Error(w, "bad arguments", http.StatusBadRequest)
		return
	}
	args := []reflect.Value{reflect.ValueOf(r.Context())}
	for i := 1; i < t.NumIn(); i++ {
		v, err := s.decodeArg(t.In(i), raw[i-1])
		if err != nil {
			http.Error(w, fmt.Sprintf("argument %d: %v", i, err), http.StatusBadRequest)
			return
		}
		args = append(args, v)
	}
	out := m.Call(args)
	// Most methods end with an error; HasVaultFile has none.
	if n := len(out); n > 0 && t.Out(n-1) == errType {
		if e := out[n-1]; !e.IsNil() {
			writeError(w, e.Interface().(error))
			return
		}
		out = out[:n-1]
	}
	res := make([]any, 0, len(out))
	for _, v := range out {
		x := v.Interface()
		if info, ok := x.(runner.Info); ok {
			info.Version, info.CanUpdate = s.Version, s.Update != nil
			x = info
		}
		res = append(res, x)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(res)
}

func (s *Server) decodeArg(t reflect.Type, raw json.RawMessage) (reflect.Value, error) {
	v := reflect.New(t)
	if err := json.Unmarshal(raw, v.Interface()); err != nil {
		return reflect.Value{}, err
	}
	// Harnesses come as IDs and are the runner's own.
	var err error
	switch x := v.Interface().(type) {
	case *[]harness.Harness:
		*x, err = s.harnesses(*x)
	case *runner.CloneReq:
		x.Creds, err = s.harnesses(x.Creds)
	}
	return v.Elem(), err
}

func (s *Server) harnesses(in []harness.Harness) ([]harness.Harness, error) {
	out := []harness.Harness{}
	for _, x := range in {
		h, err := s.Harnesses.Get(x.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, nil
}

func writeError(w http.ResponseWriter, err error) {
	b := errorBody{Error: err.Error()}
	var scan *runner.ScanError
	switch {
	case errors.As(err, &scan):
		b.Kind, b.Scan = "scan", scan
	case errors.Is(err, runner.ErrNotFound):
		b.Kind = "not_found"
	case errors.Is(err, os.ErrNotExist):
		b.Kind = "not_exist"
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(b)
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "no streaming", http.StatusInternalServerError)
		return
	}
	ch := make(chan Event, 64)
	s.mu.Lock()
	if s.subs == nil {
		s.subs = map[chan Event]struct{}{}
	}
	s.subs[ch] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	fl.Flush()
	enc := json.NewEncoder(w)
	if enc.Encode(Event{Type: "hello", Boot: boot}) != nil {
		return
	}
	fl.Flush()
	ping := time.NewTicker(30 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-ch:
			if enc.Encode(ev) != nil {
				return
			}
		case <-ping.C:
			if enc.Encode(Event{Type: "ping"}) != nil {
				return
			}
		}
		fl.Flush()
	}
}

// upgrade takes over the connection of an upgrade request.
func upgrade(w http.ResponseWriter) (net.Conn, *bufio.ReadWriter, error) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("no hijacking")
	}
	c, rw, err := hj.Hijack()
	if err != nil {
		return nil, nil, err
	}
	_, err = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: cot-stream\r\nConnection: Upgrade\r\n\r\n")
	if err == nil {
		err = rw.Flush()
	}
	if err != nil {
		c.Close()
		return nil, nil, err
	}
	return c, rw, nil
}

// attachHeader carries Attach's arguments.
type attachHeader struct {
	Ref string           `json:"ref"`
	Req runner.AttachReq `json:"req"`
}

func (s *Server) attach(w http.ResponseWriter, r *http.Request) {
	var h attachHeader
	if err := json.Unmarshal([]byte(r.Header.Get("X-Cot-Attach")), &h); err != nil {
		http.Error(w, "bad attach header", http.StatusBadRequest)
		return
	}
	c, rw, err := upgrade(w)
	if err != nil {
		return
	}
	defer c.Close()
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	defer cancel()

	resize := make(chan runner.WindowSize, 4)
	h.Req.Resize = resize
	in, inW := io.Pipe()
	out := &proto.FrameWriter{W: c}
	go func() {
		defer inW.Close()
		defer cancel()
		for {
			typ, p, err := proto.ReadFrame(rw)
			if err != nil {
				return
			}
			switch typ {
			case proto.FrameData:
				if _, err := inW.Write(p); err != nil {
					return
				}
			case proto.FrameResize:
				var ws runner.WindowSize
				if json.Unmarshal(p, &ws) == nil {
					select {
					case resize <- ws:
					default:
					}
				}
			}
		}
	}()
	code, err := s.R.Attach(ctx, h.Ref, h.Req, struct {
		io.Reader
		io.Writer
	}{in, out.Stream(proto.FrameData)})
	ex := proto.ExecExit{Code: code}
	if err != nil {
		ex.Error = err.Error()
	}
	b, _ := json.Marshal(ex)
	_ = out.Frame(proto.FrameExit, b)
}

func (s *Server) agent(w http.ResponseWriter, r *http.Request) {
	up, err := s.R.DialAgent(r.Context(), r.URL.Query().Get("ref"))
	if err != nil {
		writeError(w, err)
		return
	}
	defer up.Close()
	c, rw, err := upgrade(w)
	if err != nil {
		return
	}
	defer c.Close()
	splice(c, rw.Reader, up)
}

// splice copies both ways until either side ends. br holds bytes already
// read from a.
func splice(a net.Conn, br *bufio.Reader, b net.Conn) {
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(b, br); closeWrite(b); done <- struct{}{} }()
	go func() { _, _ = io.Copy(a, b); closeWrite(a); done <- struct{}{} }()
	<-done
	<-done
}

func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	} else {
		_ = c.Close()
	}
}
