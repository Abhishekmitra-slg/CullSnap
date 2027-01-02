// Package reread makes sure that the end of a local socket is noticed. Windows
// sometimes never completes a read that was started as the other side closed, about once in a
// thousand closes; a read started afterwards reports the end. So a read is
// given up now and then and started again. It imports the standard library only.
package reread

import (
	"errors"
	"io"
	"net"
	"os"
	"time"
)

const every = 2 * time.Second

// Conn returns conn with reads that notice its end. It takes over conn's read
// deadline, so hand it on only after a greeting that has a limit of its own.
func Conn(conn net.Conn) io.ReadWriteCloser { return rereading{conn, every} }

type rereading struct {
	net.Conn
	every time.Duration
}

func (r rereading) Read(p []byte) (int, error) {
	for {
		if err := r.SetReadDeadline(time.Now().Add(r.every)); err != nil {
			return 0, err // closed on this side
		}
		n, err := r.Conn.Read(p)
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			return n, err // io.EOF has to stay as it is
		}
		if n > 0 {
			return n, nil
		}
	}
}
