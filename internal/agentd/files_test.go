package agentd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sugetek/cot/internal/proto"
)

func TestPutFile(t *testing.T) {
	m := &Manager{}
	if _, err := m.PutFile(proto.FileReq{ID: "f1", Name: "a.txt"}); err == nil {
		t.Error("took a file without a place for it")
	}
	m.Files = filepath.Join(t.TempDir(), "files")
	for range 2 { // the same one may come again
		p, err := m.PutFile(proto.FileReq{ID: "f1", Name: "my notes.md", Data: []byte("x\x00y")})
		if b, _ := os.ReadFile(p); err != nil || p != filepath.Join(m.Files, "f1", "my notes.md") || string(b) != "x\x00y" {
			t.Fatalf("%s %q %v", p, b, err)
		}
	}
	for _, bad := range []proto.FileReq{{ID: "f1", Name: "../x"}, {ID: "f1", Name: ".."}, {ID: "f1", Name: "."}, {ID: "f1"}, {ID: "..", Name: "x"}, {ID: "f1", Name: "/etc/x"}} {
		if p, err := m.PutFile(bad); err == nil {
			t.Errorf("%+v went to %s", bad, p)
		}
	}
}
