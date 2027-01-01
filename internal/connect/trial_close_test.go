//go:build trial

package connect

import (
	"bufio"
	"cullsnap/internal/reread"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestTrialChild(t *testing.T) {
	socket := os.Getenv("TRIAL_SOCKET")
	if socket == "" {
		return
	}
	conn, err := net.Dial("unix", socket)
	if err != nil {
		os.Exit(3)
	}
	_, _ = io.WriteString(conn, "hello\n")
	_, _ = bufio.NewReader(conn).ReadString('\n')
	os.Exit(0) // without closing, as a killed program
}

func TestTrialClose(t *testing.T) {
	dir, err := os.MkdirTemp("", "cs")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "s")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	type outcome struct{ first, again string }
	results := make(chan outcome, 1)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				r := bufio.NewReader(conn)
				if _, err := r.ReadString('\n'); err != nil {
					results <- outcome{first: "greeting: " + err.Error()}
					return
				}
				_, _ = io.WriteString(conn, "ok\n")
				start := time.Now()
				_, err := io.Copy(io.Discard, io.MultiReader(io.LimitReader(r, int64(r.Buffered())), reread.Conn(conn)))
				o := outcome{first: "eof"}
				if err != nil {
					o.first = err.Error()
				}
				if took := time.Since(start); took > time.Second {
					o.again = "slow"
				}
				results <- o
			}()
		}
	}()

	run := func(name string, n int, client func() error) {
		counts := map[outcome]int{}
		start := time.Now()
		hung := 0
		for i := 0; i < n && hung < 20 && time.Since(start) < 4*time.Minute; i++ {
			if err := client(); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			o := <-results
			counts[o]++
			if o.again == "slow" {
				hung++
			}
		}
		for o, c := range counts {
			t.Logf("%s: %d times first=%q again=%q", name, c, o.first, o.again)
		}
	}
	dial := func(before time.Duration, halfFirst bool) func() error {
		return func() error {
			conn, err := net.Dial("unix", socket)
			if err != nil {
				return err
			}
			if _, err := io.WriteString(conn, "hello\n"); err != nil {
				return err
			}
			if _, err := bufio.NewReader(conn).ReadString('\n'); err != nil {
				return err
			}
			time.Sleep(before)
			if halfFirst {
				if err := conn.(*net.UnixConn).CloseWrite(); err != nil {
					return err
				}
			}
			return conn.Close()
		}
	}
	run("close at once", 100000, dial(0, false))
	run("close after 5ms", 10000, dial(5*time.Millisecond, false))
	run("half close, then close", 100000, dial(0, true))
	run("process ends", 3000, func() error {
		cmd := exec.Command(os.Args[0], "-test.run=TestTrialChild$")
		cmd.Env = append(os.Environ(), "TRIAL_SOCKET="+socket)
		return cmd.Run()
	})
}
