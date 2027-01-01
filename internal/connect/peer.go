//go:build linux || darwin

package connect

import "fmt"

// sameUser accepts the user at the other end of the socket only if it is this one.
func sameUser(peer, own int) error {
	if peer != own {
		return fmt.Errorf("user %d connected", peer)
	}
	return nil
}
