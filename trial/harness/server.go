// Package harness: throwaway app side of the bridge trial, a minimal MCP server on a unix socket.
package harness

import (
	"bufio"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

type Server struct {
	Path, Secret string
	Conns        atomic.Int32
	Refused      atomic.Int32
	Log          func(string)
	l            net.Listener
	mu           sync.Mutex
	open         []net.Conn
}

func Start(dir string, log func(string)) (*Server, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	s := &Server{Path: filepath.Join(dir, hex.EncodeToString(b[:4])+".sock"), Secret: hex.EncodeToString(b), Log: log}
	l, err := net.Listen("unix", s.Path)
	if err != nil {
		return nil, err
	}
	s.l = l
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s, nil
}

func (s *Server) Close() {
	_ = s.l.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.open {
		_ = c.Close()
	}
}

var Picture = func() []byte { b := make([]byte, 3<<20); _, _ = rand.Read(b); return b }()

func (s *Server) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReaderSize(c, 1<<16)
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	line, err := r.ReadBytes('\n')
	var h struct{ Secret string }
	if err != nil || json.Unmarshal(line, &h) != nil || subtle.ConstantTimeCompare([]byte(h.Secret), []byte(s.Secret)) != 1 {
		s.Refused.Add(1)
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	s.Conns.Add(1)
	s.mu.Lock()
	s.open = append(s.open, c)
	s.mu.Unlock()
	_, _ = io.WriteString(c, "ok\n")
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			s.Log("closed")
			return
		}
		var m struct {
			ID     json.RawMessage
			Method string
			Params json.RawMessage
		}
		if json.Unmarshal(line, &m) != nil {
			s.Log("bad json")
			continue
		}
		p := string(m.Params)
		if len(p) > 300 {
			p = p[:300]
		}
		s.Log(m.Method + " " + p)
		if m.ID == nil {
			continue
		}
		var res any
		switch m.Method {
		case "initialize":
			var q struct{ ProtocolVersion string }
			_ = json.Unmarshal(m.Params, &q)
			res = map[string]any{"protocolVersion": q.ProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "cullsnap", "version": "0"}}
		case "tools/list":
			res = map[string]any{"tools": []any{map[string]any{"name": "photo_view", "description": "Shows one photo ünïcode", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}}}}
		case "tools/call":
			res = map[string]any{"content": []any{map[string]any{"type": "image", "mimeType": "image/jpeg", "data": base64.StdEncoding.EncodeToString(Picture)}}}
		default:
			b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32601, "message": "Method not found"}})
			_, _ = c.Write(append(b, '\n'))
			continue
		}
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": res})
		if _, err := c.Write(append(b, '\n')); err != nil {
			return
		}
	}
}
