package proto

import (
	"encoding/binary"
	"fmt"
	"io"
	"sync"
)

// Commands and terminals in the sandbox (GET /v1/exec). The agent answers 101
// with "Upgrade: cot-exec" and starts nothing before it has read a FrameStart,
// so a caller that got no 101 may run the command another way. From then on
// both sides send frames until the agent sends FrameExit. When the connection
// ends earlier, the agent stops the command.
const ExecUpgrade = "cot-exec"

// Frames: a type byte, the length (4 bytes, big endian) and the payload.
const (
	FrameStart    = 's' // to the agent: JSON ExecStart, first and once
	FrameData     = 'd' // input; or output, which a terminal does not split
	FrameStderr   = 'e' // the error output of a command
	FrameInputEnd = 'z' // no more input
	FrameResize   = 'r' // JSON with cols and rows
	FrameHangup   = 'h' // stop it, and still send FrameExit
	FrameExit     = 'x' // JSON ExecExit, last
)

// MaxFrame is the largest payload of a frame.
const MaxFrame = 4 << 20

// ExecStart is a command to run. Its environment is Env and the defaults for
// the user, nothing of the agent's own.
type ExecStart struct {
	Command []string          `json:"command"`
	UID     uint32            `json:"uid"`
	Env     map[string]string `json:"env,omitempty"`
	Cwd     string            `json:"cwd,omitempty"` // empty: the home folder
	TTY     bool              `json:"tty,omitempty"`
	Cols    int               `json:"cols,omitempty"`
	Rows    int               `json:"rows,omitempty"`
}

// ExecSize is a terminal's new size.
type ExecSize struct {
	Cols int `json:"cols"`
	Rows int `json:"rows"`
}

// ExecExit ends a stream. Error says why the command could not run.
type ExecExit struct {
	Code  int    `json:"code"`
	Error string `json:"error,omitempty"`
}

// WriteFrame writes one frame.
func WriteFrame(w io.Writer, typ byte, p []byte) error {
	if len(p) > MaxFrame {
		return fmt.Errorf("frame of %d bytes", len(p))
	}
	b := make([]byte, 5, 5+len(p))
	b[0] = typ
	binary.BigEndian.PutUint32(b[1:], uint32(len(p)))
	_, err := w.Write(append(b, p...))
	return err
}

// ReadFrame reads one frame.
func ReadFrame(r io.Reader) (byte, []byte, error) {
	var h [5]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(h[1:])
	if n > MaxFrame {
		return 0, nil, fmt.Errorf("frame of %d bytes", n)
	}
	p := make([]byte, n)
	_, err := io.ReadFull(r, p)
	return h[0], p, err
}

// FrameWriter writes whole frames from several goroutines.
type FrameWriter struct {
	mu sync.Mutex
	W  io.Writer
}

// Frame writes one frame.
func (f *FrameWriter) Frame(typ byte, p []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return WriteFrame(f.W, typ, p)
}

// Stream returns a writer that sends what it gets in frames of one type.
func (f *FrameWriter) Stream(typ byte) io.Writer { return frameStream{f, typ} }

type frameStream struct {
	f   *FrameWriter
	typ byte
}

func (s frameStream) Write(p []byte) (int, error) {
	const chunk = 256 << 10
	for i := 0; i < len(p); i += chunk {
		if err := s.f.Frame(s.typ, p[i:min(len(p), i+chunk)]); err != nil {
			return i, err
		}
	}
	return len(p), nil
}
