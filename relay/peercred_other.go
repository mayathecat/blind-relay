//go:build !linux

package relay

import "net"

// peerUID isn't known outside Linux (development only): the socket's mode is the check.
func peerUID(*net.UnixConn) (uint32, bool, error) {
	return 0, false, nil
}
