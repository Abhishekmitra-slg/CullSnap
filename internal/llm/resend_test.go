package llm_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"cullsnap/internal/llm"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The frames of HTTP/2 that the server below needs.
const (
	frameData         = 0x0
	frameRSTStream    = 0x3
	frameSettings     = 0x4
	frameWindowUpdate = 0x8

	flagEndStream = 0x1 // of data
	flagAck       = 0x1 // of settings
	refusedStream = 0x7
)

func writeFrame(w io.Writer, kind, flags byte, stream uint32, payload []byte) {
	frame := []byte{byte(len(payload) >> 16), byte(len(payload) >> 8), byte(len(payload)), kind, flags}
	frame = binary.BigEndian.AppendUint32(frame, stream)
	_, _ = w.Write(append(frame, payload...))
}

// refuseThenDrop refuses the first stream after part of its body, which makes
// Go's transport send the request again, reads that one in full and then drops
// the connection without an answer.
func refuseThenDrop(conn net.Conn, refused, read *atomic.Int32) {
	defer conn.Close() //nolint:errcheck // test
	preface := make([]byte, 24)
	if _, err := io.ReadFull(conn, preface); err != nil {
		return
	}
	writeFrame(conn, frameSettings, 0, 0, nil)
	var first uint32
	for {
		header := make([]byte, 9)
		if _, err := io.ReadFull(conn, header); err != nil {
			return
		}
		length := int(header[0])<<16 | int(header[1])<<8 | int(header[2])
		kind, flags := header[3], header[4]
		stream := binary.BigEndian.Uint32(header[5:])
		if _, err := io.CopyN(io.Discard, conn, int64(length)); err != nil {
			return
		}
		switch {
		case kind == frameSettings && flags&flagAck == 0:
			writeFrame(conn, frameSettings, flagAck, 0, nil)
		case kind == frameData:
			grant := binary.BigEndian.AppendUint32(nil, uint32(max(length, 1)))
			writeFrame(conn, frameWindowUpdate, 0, 0, grant)
			if first == 0 {
				first = stream
				refused.Add(1)
				writeFrame(conn, frameRSTStream, 0, stream, binary.BigEndian.AppendUint32(nil, refusedStream))
				continue
			}
			if stream == first {
				continue
			}
			writeFrame(conn, frameWindowUpdate, 0, stream, grant)
			if flags&flagEndStream != 0 {
				read.Add(1)
				return
			}
		}
	}
}

// Go's transport can send a request a second time by itself. A second try that
// the server has read in full may be billed, whatever became of the first one.
func TestResentRequestMayBeBilled(t *testing.T) {
	certs := httptest.NewTLSServer(http.NotFoundHandler())
	defer certs.Close()
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: certs.TLS.Certificates, NextProtos: []string{"h2"}, MinVersion: tls.VersionTLS12,
	})
	require.NoError(t, err)
	defer listener.Close() //nolint:errcheck // test
	var refused, read atomic.Int32
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go refuseThenDrop(conn, &refused, &read)
		}
	}()

	roots := x509.NewCertPool()
	roots.AddCert(certs.Certificate())
	c, err := llm.NewClient(llm.Endpoint{BaseURL: "https://" + listener.Addr().String(), RootCAs: roots})
	require.NoError(t, err)

	// Repeated, because a late report of the first try could undo the second.
	for n := range int32(20) {
		_, err = c.Do(context.Background(), llm.Call{
			Method: http.MethodPost, Path: "/chat/completions", Body: make([]byte, 1<<20), Limit: 100,
		})
		var failed *llm.Error
		require.ErrorAs(t, err, &failed)
		require.Equal(t, n+1, refused.Load())
		require.Equal(t, n+1, read.Load(), "the request was not sent a second time and read")
		assert.Equal(t, llm.Unknown, failed.Kind)
		assert.Equal(t, llm.BilledMaybe, failed.Billed)
		if t.Failed() {
			return
		}
	}
}
