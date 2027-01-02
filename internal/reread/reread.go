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
	"syscall"
	"time"
)

const every = 2 * time.Second

// aborted is ERROR_OPERATION_ABORTED of Windows, which has also ended a read
// that was only meant to be given up. Nothing was read then, so it is started
// again, but not for ever. No other system has an error of this number.
const (
	aborted     = syscall.Errno(995)
	abortsInRow = 10
)

// Conn returns conn with reads that notice its end. It takes over conn's read
// deadline, so hand it on only after a greeting that has a limit of its own.
func Conn(conn net.Conn) io.ReadWriteCloser { return rereading{conn, every} }

type rereading struct {
	net.Conn
	every time.Duration
}

func (r rereading) Read(p []byte) (int, error) {
	for aborts := 0; ; {
		if err := r.SetReadDeadline(time.Now().Add(r.every)); err != nil {
			return 0, err // closed on this side
		}
		n, err := r.Conn.Read(p)
		switch {
		case errors.Is(err, os.ErrDeadlineExceeded):
			aborts = 0
		case errors.Is(err, aborted) && aborts < abortsInRow:
			aborts++
		default:
			return n, err // io.EOF has to stay as it is
		}
		if n > 0 {
			return n, nil
		}
	}
}
