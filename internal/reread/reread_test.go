package reread

import (
	"bytes"
	"crypto/rand"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func pair(t *testing.T) (server, client net.Conn) {
	t.Helper()
	// Short: a socket's path has little room.
	dir, err := os.MkdirTemp("", "cs")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	ln, err := net.Listen("unix", filepath.Join(dir, "s"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	client, err = net.Dial("unix", ln.Addr().String())
	require.NoError(t, err)
	server, err = ln.Accept()
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = client.Close()
		_ = server.Close()
	})
	return server, client
}

// Reads that are given up all the time must lose and repeat nothing.
func TestNothingIsLostBetweenReads(t *testing.T) {
	server, client := pair(t)
	sent := make([]byte, 300_000)
	_, err := rand.Read(sent)
	require.NoError(t, err)
	go func() {
		for rest := sent; len(rest) > 0; {
			n := min(1+int(rest[0])*10, len(rest))
			if _, err := client.Write(rest[:n]); err != nil {
				break
			}
			if rest[0] < 40 {
				time.Sleep(time.Duration(rest[0]%4) * time.Millisecond)
			}
			rest = rest[n:]
		}
		_ = client.Close()
	}()
	var got bytes.Buffer
	_, err = io.Copy(&got, rereading{server, time.Millisecond, patience})
	require.NoError(t, err)
	assert.True(t, bytes.Equal(sent, got.Bytes()), "got %d bytes of %d", got.Len(), len(sent))
}

func TestClosingThisSideEndsARead(t *testing.T) {
	server, _ := pair(t)
	done := make(chan error, 1)
	go func() {
		_, err := rereading{server, time.Millisecond, patience}.Read(make([]byte, 1))
		done <- err
	}()
	time.Sleep(20 * time.Millisecond)
	require.NoError(t, server.Close())
	select {
	case err := <-done:
		assert.ErrorIs(t, err, net.ErrClosed)
	case <-time.After(10 * time.Second):
		t.Fatal("the read did not end")
	}
}

// missed is a read that never hears of the other side's end, until it is
// started again.
type missed struct {
	net.Conn
	reads int
}

func (m *missed) SetReadDeadline(time.Time) error { return nil }

func (m *missed) Read([]byte) (int, error) {
	m.reads++
	if m.reads == 1 {
		return 0, os.ErrDeadlineExceeded
	}
	return 0, io.EOF
}

func TestAMissedEndIsFoundByTheNextRead(t *testing.T) {
	conn := &missed{}
	_, err := Conn(conn).Read(make([]byte, 1))
	assert.Equal(t, io.EOF, err)
	assert.Equal(t, 2, conn.reads)
}

// aborts is a read that Windows ends with "aborted" a number of times.
type aborts struct {
	net.Conn
	left int
}

func (a *aborts) SetReadDeadline(time.Time) error { return nil }

func (a *aborts) Read([]byte) (int, error) {
	if a.left == 0 {
		return 0, io.EOF
	}
	a.left--
	return 0, &net.OpError{Op: "read", Err: os.NewSyscallError("wsarecv", aborted)}
}

// Many aborts can follow each other within moments on a busy computer.
func TestAnAbortedReadIsStartedAgain(t *testing.T) {
	conn := &aborts{left: 100}
	_, err := Conn(conn).Read(make([]byte, 1))
	assert.Equal(t, io.EOF, err)
	assert.Zero(t, conn.left)
}

func TestReadsThatStayAbortedEndWithTheError(t *testing.T) {
	conn := &aborts{left: 1 << 30}
	_, err := rereading{conn, every, 20 * time.Millisecond}.Read(make([]byte, 1))
	assert.ErrorIs(t, err, aborted)
}

// Each end of each socket server has to use this, and on Linux or macOS nothing
// would fail if one stopped.
func TestBothEndsOfBothSocketServersUseIt(t *testing.T) {
	for _, file := range []string{
		"../connect/listener.go", "../connect/pipe/run.go",
		"../agent/toolserver/listener.go", "../agent/bridge/bridge.go",
	} {
		source, err := os.ReadFile(filepath.FromSlash(file))
		require.NoError(t, err)
		assert.Contains(t, string(source), "reread.Conn(conn)", file)
	}
}
