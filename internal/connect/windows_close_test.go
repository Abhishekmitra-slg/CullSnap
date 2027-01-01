package connect

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A trial, not to be merged: which way of closing a connection as soon as it was
// accepted does the program at the other end always notice?
func TestTrialRefusedAtOnce(t *testing.T) {
	unix := func(c net.Conn) *net.UnixConn { return c.(*net.UnixConn) }
	ways := map[string]func(c net.Conn) []error{
		"close": func(c net.Conn) []error { return []error{c.Close()} },
		"write then close": func(c net.Conn) []error {
			_, err := c.Write([]byte("no busy\n"))
			return []error{err, c.Close()}
		},
		"shut down writing then close": func(c net.Conn) []error {
			return []error{unix(c).CloseWrite(), c.Close()}
		},
		"shut down both then close": func(c net.Conn) []error {
			return []error{unix(c).CloseWrite(), unix(c).CloseRead(), c.Close()}
		},
		"wait 1ms then close": func(c net.Conn) []error {
			time.Sleep(time.Millisecond)
			return []error{c.Close()}
		},
	}
	for name, way := range ways {
		for _, greets := range []bool{false, true} {
			ln, err := net.Listen("unix", filepath.Join(t.TempDir(), "s.sock"))
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				for {
					conn, err := ln.Accept()
					if err != nil {
						return
					}
					for _, err := range way(conn) {
						if err != nil {
							t.Log(name, err)
						}
					}
				}
			}()
			missed, tries := 0, 0
			for start := time.Now(); tries < 30000 && missed < 20 && time.Since(start) < 40*time.Second; tries++ {
				conn, err := net.Dial("unix", ln.Addr().String())
				if err != nil {
					t.Fatal(err)
				}
				if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
					t.Fatal(err)
				}
				if greets {
					_, _ = conn.Write([]byte("hello\n"))
				}
				if _, err := conn.Read(make([]byte, 16)); errors.Is(err, os.ErrDeadlineExceeded) {
					missed++
				}
				_ = conn.Close()
			}
			t.Logf("RESULT %-30s greets=%v: %d of %d not noticed", name, greets, missed, tries)
			_ = ln.Close()
			<-done
		}
	}
}

// The same through the manager, with as many silent connections as it reads.
func TestTrialOneTooMany(t *testing.T) {
	f := newFixture(t)
	if _, err := f.manager.Create("a", "script", 1); err != nil {
		t.Fatal(err)
	}
	dial := func() net.Conn {
		conn, err := net.Dial("unix", f.address())
		if err != nil {
			t.Fatal(err)
		}
		if err := conn.SetDeadline(time.Now().Add(20 * time.Second)); err != nil {
			t.Fatal(err)
		}
		return conn
	}
	for round := range 40 {
		var silent []net.Conn
		for range maxPending {
			silent = append(silent, dial())
		}
		extra, start := dial(), time.Now()
		_, err := extra.Read(make([]byte, 1))
		if took := time.Since(start); took > time.Second {
			t.Errorf("round %d: the extra one: %v after %v", round, err, took)
		}
		_ = extra.Close()
		for _, conn := range silent {
			_ = conn.Close()
		}
		// Until the manager has seen them go.
		time.Sleep(100 * time.Millisecond)
	}
}
