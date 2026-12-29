package auth

import (
	"context"
	"net"
	"os"
	"testing"
)

// Only Linux says who owns a loopback connection; see Local for macOS.
func TestTCPConnContextFindsOwnUID(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		c, err := net.Dial("tcp", l.Addr().String())
		if err == nil {
			defer c.Close()
			buf := make([]byte, 1)
			_, _ = c.Read(buf)
		}
	}()
	c, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	p := PeerFrom(TCPConnContext(context.Background(), c))
	if !p.OK || p.UID != os.Getuid() {
		t.Fatalf("peer %+v, want uid %d", p, os.Getuid())
	}
}
