//go:build !linux && !darwin

package connect

import "net"

// samePeer has no call to ask with here. On Windows the rights of the user's
// profile, where the socket lies, keep other users out.
func samePeer(net.Conn) error { return nil }
