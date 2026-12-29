package auth

import "golang.org/x/sys/unix"

func peerCred(fd int) Peer {
	c, err := unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)
	if err != nil {
		return Peer{}
	}
	return Peer{UID: int(c.Uid), PID: int(c.Pid), OK: true}
}
