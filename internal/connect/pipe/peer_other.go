//go:build !linux && !darwin

package pipe

import "net"

// SamePeer has no call to ask with here. On Windows the rights of the user's
// profile, where the socket lies, keep other users out.
func SamePeer(net.Conn) error { return nil }
