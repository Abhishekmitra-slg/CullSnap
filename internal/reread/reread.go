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
// again. No other system has an error of this number.
const aborted = syscall.Errno(995)

// How long reads may be aborted one after another, and the pause between them.
// A time and not a count: many can come within a few milliseconds, and the
// connection still works.
const (
	patience = 10 * time.Second
	pause    = time.Millisecond
)

// Conn returns conn with reads that notice its end. It takes over conn's read
// deadline, so hand it on only after a greeting that has a limit of its own.
func Conn(conn net.Conn) io.ReadWriteCloser { return rereading{conn, every, patience} }

type rereading struct {
	net.Conn
	every, patience time.Duration
}

func (r rereading) Read(p []byte) (int, error) {
	var abortedSince time.Time
	for {
		if err := r.SetReadDeadline(time.Now().Add(r.every)); err != nil {
			return 0, err // closed on this side
		}
		n, err := r.Conn.Read(p)
		switch {
		case errors.Is(err, os.ErrDeadlineExceeded):
			abortedSince = time.Time{}
		case errors.Is(err, aborted):
			if abortedSince.IsZero() {
				abortedSince = time.Now()
			} else if time.Since(abortedSince) > r.patience {
				return n, err
			}
			time.Sleep(pause)
		default:
			return n, err // io.EOF has to stay as it is
		}
		if n > 0 {
			return n, nil
		}
	}
}
