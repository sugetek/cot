package service

import "testing"

func TestOutdated(t *testing.T) {
	for _, c := range []struct{ here, server, want string }{
		{"v0.5.0", "v0.5.3", ""}, {"v0.5.0", "", OutdatedServer}, {"v0.10.0", "v0.9.1", OutdatedServer},
		{"v0.5.0", "v1.0.0", OutdatedHere}, {"dev", "v0.1.0", ""}, {"v0.5.0", "dev", ""},
	} {
		if got := outdated(c.here, c.server); got != c.want {
			t.Errorf("%s here, %s there: %q, want %q", c.here, c.server, got, c.want)
		}
	}
}
