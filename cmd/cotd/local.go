package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/tuanna-hsp/cot/internal/client"
)

// cotd --local serves one user on their own computer: sessions work in local
// folders, without sandboxes, and nothing is reachable from other machines.

const localWebListen = "127.0.0.1:7790" // beside a tunnel to a server on 7780

// serverOnly are the flags that make cotd reachable from elsewhere or need
// sandboxes.
var serverOnly = []string{"tailscale-hostname", "tailscale-funnel", "no-local-runner", "public-listen", "public-url", "hooks-url", "web-host", "bootstrap-admin", "database-url-file"}

// localDefaults adapts cfg to --local. given has the flags that were set.
func localDefaults(cfg *config, given map[string]bool) error {
	for _, f := range serverOnly {
		if given[f] {
			return fmt.Errorf("--local serves only this computer and its user; leave out --%s", f)
		}
	}
	if os.Geteuid() == 0 {
		return errors.New("--local runs agents as you: start it as your own user, not as root")
	}
	if !given["data-dir"] {
		dir, err := client.LocalDataDir()
		if err != nil {
			return err
		}
		cfg.dataDir = dir
	}
	if !given["socket"] {
		cfg.socket = filepath.Join(cfg.dataDir, "cotd.sock")
	}
	if !given["secrets-key"] {
		cfg.secretsKey = filepath.Join(cfg.dataDir, "secrets.key")
	}
	if !given["web-listen"] {
		cfg.webListen = localWebListen
	}
	// A previewed page may call every port of its session's machine. Here
	// that would be all of the user's own services.
	cfg.previewPorts = nil
	cfg.bootstrap = fmt.Sprintf("%s:%d", localUserID(), os.Getuid())
	return nil
}

// openRunning returns an address that opens the local cotd that runs already,
// or "" if none does. A second one would take the first one's socket.
func openRunning(socket string) (string, error) {
	c, err := net.DialTimeout("unix", socket, time.Second)
	if err != nil {
		return "", nil
	}
	c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var out struct {
		URL string `json:"url"`
	}
	if err := client.New(socket).Do(ctx, "POST", "/api/v1/local/open", nil, &out); err != nil {
		return "", fmt.Errorf("Cot already runs on this computer (%s), but does not answer: %w", socket, err)
	}
	return out.URL, nil
}

var notID = regexp.MustCompile(`[^a-z0-9]+`)

func localUserID() string {
	if u, err := user.Current(); err == nil {
		id := strings.Trim(notID.ReplaceAllString(strings.ToLower(u.Username), "-"), "-")
		if len(id) > 30 {
			id = strings.TrimRight(id[:30], "-")
		}
		if id != "" && id[0] >= 'a' && id[0] <= 'z' {
			return id
		}
	}
	return "me"
}
