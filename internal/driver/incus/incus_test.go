package incus

import (
	"strings"
	"testing"
)

func TestParseVersion(t *testing.T) {
	cases := map[string][3]int{"6.0.7": {6, 0, 7}, "6.23": {6, 23, 0}, "6.0.0-ubuntu1": {6, 0, 0}}
	for in, want := range cases {
		got, ok := parseVersion(in)
		if !ok || got != want {
			t.Errorf("parseVersion(%q) = %v %v, want %v", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "x", "6"} {
		if _, ok := parseVersion(in); ok {
			t.Errorf("parseVersion(%q) should fail", in)
		}
	}
	if !versionLess([3]int{6, 0, 0}, MinIncusVersion) || versionLess([3]int{6, 0, 7}, MinIncusVersion) || versionLess([3]int{6, 23, 0}, MinIncusVersion) {
		t.Error("versionLess wrong")
	}
}

func TestDropTo(t *testing.T) {
	if got := dropTo(0, []string{"id"}); len(got) != 1 {
		t.Errorf("root: %v", got)
	}
	got := dropTo(1000, []string{"id", "-G"})
	want := []string{"setpriv", "--reuid=1000", "--regid=1000", "--init-groups", "--", "id", "-G"}
	if len(got) != len(want) {
		t.Fatalf("dropTo = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("dropTo = %v", got)
		}
	}
}

func TestSystemFiles(t *testing.T) {
	files := map[string]string{}
	for _, f := range systemFiles {
		files[f.path] = f.content
	}
	if !strings.Contains(files["/etc/systemd/system/cot-agent.service"], "\nOOMPolicy=continue\n") {
		t.Error("a process that runs out of memory would take the agent down")
	}
	if c, ok := files["/etc/systemd/system/tmp.mount"]; !ok || c != "" {
		t.Error("tmp.mount is not masked: /tmp would be in memory")
	}
	if !strings.HasPrefix(files["/etc/tmpfiles.d/cot-tmp.conf"], "D /tmp 1777 root root ") {
		t.Error("/tmp is not emptied at boot")
	}
}

// Sandboxes made before a change to the system files must get it.
func TestAgentSumCoversSystemFiles(t *testing.T) {
	old, before := systemFiles, agentSum([]byte("agent"))
	defer func() { systemFiles = old }()
	systemFiles = old[:len(old)-1]
	if agentSum([]byte("agent")) == before {
		t.Error("a changed system file does not change the sum")
	}
}

func TestReferenced(t *testing.T) {
	out := "Qgroupid    Referenced    Exclusive   Path \n--------    ----------    ---------   ---- \n0/258        722513920       106496   containers/bld-6db31a1a07f7\n"
	if got := referenced(out); got != 722513920 {
		t.Errorf("got %d", got)
	}
	if got := referenced("ERROR: quotas not enabled\n"); got != 0 {
		t.Errorf("without quotas: %d", got)
	}
}
