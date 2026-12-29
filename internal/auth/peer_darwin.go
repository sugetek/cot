package auth

import "golang.org/x/sys/unix"

func peerCred(fd int) Peer {
	c, err := unix.GetsockoptXucred(fd, unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
	if err != nil {
		return Peer{}
	}
	return Peer{UID: int(c.Uid), PID: -1, OK: true}
}
