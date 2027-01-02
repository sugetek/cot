package harness

import (
	"encoding/json"
	"testing"
)

func TestModes(t *testing.T) {
	r := Builtin()
	for _, h := range r.List() {
		if h.Agent() && len(h.NativeModes(ModeAsk)) == 0 {
			t.Errorf("%s has no mode that asks", h.ID)
		}
	}
	for _, c := range []struct{ id, native, cur, want string }{
		{"claude", "plan", ModeYolo, ModePlan},
		{"claude", "default", ModePlan, ModeAsk},
		{"claude", "default", ModeYolo, ModeAsk}, // "approve edits myself", after a plan
		{"claude", "acceptEdits", ModePlan, ModeAsk},
		{"claude", "acceptEdits", ModeAuto, ModeAuto}, // the model has no auto mode: Cot judges
		{"claude", "bypassPermissions", ModePlan, ModeYolo},
		{"codex", "agent", ModeAsk, ModeAuto},
		{"codex", "workspace-write", ModeYolo, ModeAsk},
		{"opencode", "build", ModeYolo, ModeYolo},
		{"opencode", "plan", ModeYolo, ModePlan},
		{"opencode", "build", ModePlan, ModeAsk},
	} {
		if got := r[c.id].ModeOf(c.native, c.cur); got != c.want {
			t.Errorf("%s from %s to %s: %s, want %s", c.id, c.cur, c.native, got, c.want)
		}
	}
	if !json.Valid([]byte(openCodeAsks)) {
		t.Error("the config of OpenCode is not JSON")
	}
	for id, want := range map[string]string{"": "ask", "default": "ask", "auto": "auto", "yolo": "yolo", "plan": "plan"} {
		if got := Mode(id); got != want {
			t.Errorf("%q: %s", id, got)
		}
	}
}
