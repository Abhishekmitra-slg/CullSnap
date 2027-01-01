package connect

import (
	"net"
	"path/filepath"
	"testing"
	"time"
)

// A trial, not to be merged: does a program notice that its connection was
// closed as soon as it was accepted?
func TestTrialRefusedAtOnce(t *testing.T) {
	for _, pause := range []time.Duration{0, time.Millisecond, 20 * time.Millisecond} {
		ln, err := net.Listen("unix", filepath.Join(t.TempDir(), "s.sock"))
		if err != nil {
			t.Fatal(err)
		}
		closed := make(chan time.Time, 1)
		go func() {
			for {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				time.Sleep(pause)
				if err := conn.Close(); err != nil {
					t.Log("close:", err)
				}
				closed <- time.Now()
			}
		}()
		missed := 0
		for i := range 3000 {
			conn, err := net.Dial("unix", ln.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			n, err := conn.Read(make([]byte, 1))
			if took := time.Since(start); took > time.Second {
				missed++
				var at time.Duration
				select {
				case when := <-closed:
					at = when.Sub(start)
				case <-time.After(time.Second):
					at = -1
				}
				_, again := conn.Write([]byte("x"))
				t.Logf("pause %v try %d: read %d %v after %v; server closed at %v; write then: %v", pause, i, n, err, took, at, again)
			} else {
				<-closed
			}
			_ = conn.Close()
			if missed == 5 || (pause > 0 && i == 500) {
				break
			}
		}
		if missed > 0 {
			t.Errorf("pause %v: %d closings not noticed", pause, missed)
		}
		_ = ln.Close()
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
