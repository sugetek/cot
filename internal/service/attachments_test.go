package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/store"
)

func TestFileNames(t *testing.T) {
	for in, want := range map[string]string{
		"notes.md": "notes.md", `C:\\docs\\a b.txt`: "a b.txt", "../../etc/passwd": "passwd", "..": "file", "": "file", "a\nb\x00.md": "ab.md",
		"設計書.pdf": "設計書.pdf", ".env": ".env", strings.Repeat("é", 200) + ".csv": strings.Repeat("é", 98) + ".csv",
	} {
		if got := fileName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestFiles(t *testing.T) {
	e, _ := workEnv(t)
	ctx := context.Background()
	pdf := []byte("%PDF-1.7\x00\x01")
	s, err := e.svc.StartSession(ctx, e.alice, StartSessionReq{Environment: "myapp", Harness: "echo", ModeID: "yolo", Files: []NewFile{{Name: "spec.pdf", Data: pdf}}})
	if err != nil {
		t.Fatal(err)
	}
	ev, _ := waitEvent(t, e.svc, e.alice, s.ID, 0, proto.KindUserMessage)
	var m userMessage
	_ = json.Unmarshal(ev.Payload, &m)
	if len(m.Files) != 1 || m.Files[0].Name != "spec.pdf" || m.Files[0].Size != len(pdf) || strings.Contains(string(ev.Payload), "data") {
		t.Fatalf("message: %s", ev.Payload)
	}
	if f, err := e.svc.SessionAttachment(ctx, e.alice, s.ID, m.Files[0].ID); err != nil || string(f.Data) != string(pdf) {
		t.Fatalf("file: %v", err)
	}
	if _, err := e.svc.SessionAttachment(ctx, e.bob, s.ID, m.Files[0].ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob sees alice's file: %v", err)
	}
	// The agent is told where the file is, and it is there.
	_, evs := waitEvent(t, e.svc, e.alice, s.ID, ev.ID, proto.KindTurnCompleted)
	if p := toldPath(evs, "spec.pdf"); p == "" {
		t.Fatal("the agent was not told")
	} else if b, err := os.ReadFile(p); err != nil || string(b) != string(pdf) {
		t.Fatalf("%s: %v", p, err)
	}
	if got, _ := e.svc.GetSession(ctx, e.alice, s.ID); got.Title != "spec.pdf" {
		t.Errorf("title %q", got.Title)
	}
	for _, bad := range []Message{
		{Files: []NewFile{{Name: "a.bin", Data: []byte("a\x00b")}}},
		{Files: []NewFile{{Name: "empty.md"}}},
		{Files: []NewFile{{Name: "big.txt", Data: []byte(strings.Repeat("x", maxFileBytes+1))}}},
		{Files: make([]NewFile, maxAttached+1)},
	} {
		if err := e.svc.SendMessage(ctx, e.alice, s.ID, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%.20s accepted: %v", bad.Files[0].Name, err)
		}
	}

	// Another agent gets the earlier files again: they may be gone by then.
	x, _ := e.svc.Store.GetSandboxByID(ctx, s.SandboxID)
	_ = os.RemoveAll(filepath.Dir(toldPath(evs, "spec.pdf")))
	if err := e.svc.Store.SwitchSessionAgent(ctx, s.ID, "claude"); err != nil {
		t.Fatal(err)
	}
	cur, _ := e.svc.Store.GetSession(ctx, s.ID)
	if cur.BriefAfter == nil {
		t.Fatal("no summary is due")
	}
	list := e.svc.sentFiles(ctx, cur)
	note, err := e.svc.giveFiles(ctx, x, cur, nil, list)
	if err != nil || !strings.Contains(note, "earlier messages") {
		t.Fatalf("%q %v", note, err)
	}
	if b, err := os.ReadFile(toldPath(evs, "spec.pdf")); err != nil || string(b) != string(pdf) {
		t.Fatalf("not put back: %v", err)
	}
}

// toldPath is the path of an attached file that the echo agent repeated.
func toldPath(evs []*store.SessionEvent, name string) string {
	all := ""
	for _, ev := range evs {
		var p proto.TextPayload
		if ev.Kind == proto.KindAgentMessage && json.Unmarshal(ev.Payload, &p) == nil {
			all += p.Text
		}
	}
	return regexp.MustCompile(`/\S+/` + regexp.QuoteMeta(name)).FindString(all)
}

func TestTitleWithFiles(t *testing.T) {
	for title, want := range map[string]bool{
		"Look at this " + filesTag + " The user attached": true, filesTag + " The user": true, "Review the design": false,
	} {
		if got := repeatsPrompt(title, "Look at this"); got != want {
			t.Errorf("%s: %v", title, got)
		}
	}
}
