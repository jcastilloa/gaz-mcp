package ssh

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jcastillo/gaz-mcp/internal/sshtest"
)

func TestDialerForwardsAndRestrictsDestinations(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			c, e := listener.Accept()
			if e != nil {
				return
			}
			go func() { defer c.Close(); io.Copy(c, c) }()
		}
	}()
	s := sshtest.New(t, map[string]string{"database.internal:5432": listener.Addr().String()})
	d, err := New(s.Config, "database.internal:5432")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			c, e := d.DialContext(ctx, "tcp", "database.internal:5432")
			if e != nil {
				t.Error(e)
				return
			}
			defer c.Close()
			if e := c.SetDeadline(time.Now().Add(time.Second)); e != nil {
				t.Errorf("SQL/HTTP-compatible deadlines: %v", e)
				return
			}
			if _, e = c.Write([]byte("hello")); e != nil {
				t.Error(e)
				return
			}
			b := make([]byte, 5)
			if _, e = io.ReadFull(c, b); e != nil || string(b) != "hello" {
				t.Errorf("echo = %q, %v", b, e)
			}
		})
	}
	wg.Wait()
	if _, err := d.DialContext(context.Background(), "tcp", "other.internal:5432"); err == nil {
		t.Fatal("arbitrary destination accepted")
	}
	if _, err := d.DialContext(context.Background(), "udp", "database.internal:5432"); err == nil {
		t.Fatal("UDP accepted")
	}
	s.Disconnect()
	// Reconnect only new connections, never replay application operations.
	var c net.Conn
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		c, err = d.DialContext(context.Background(), "tcp", "database.internal:5432")
		if err == nil {
			break
		}
	}
	if err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	c.Close()
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := d.DialContext(context.Background(), "tcp", "database.internal:5432"); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("closed dialer: %v", err)
	}
}

func TestDialerRejectsUnknownHostsAndHonorsCancellation(t *testing.T) {
	s := sshtest.New(t, nil)
	if err := os.WriteFile(s.Config.KnownHosts, nil, 0600); err != nil {
		t.Fatal(err)
	}
	d, err := New(s.Config, "database.internal:5432")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.DialContext(context.Background(), "tcp", "database.internal:5432"); err == nil {
		t.Fatal("unknown host key accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := d.DialContext(ctx, "tcp", "database.internal:5432"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
}

func TestDialerHandshakeTimeout(t *testing.T) {
	s := sshtest.New(t, nil)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		c, e := listener.Accept()
		if e == nil {
			defer c.Close()
			io.Copy(io.Discard, c)
		}
	}()
	s.Config.Host = "127.0.0.1"
	s.Config.Port = listener.Addr().(*net.TCPAddr).Port
	s.Config.Timeout = 50 * time.Millisecond
	d, err := New(s.Config, "database.internal:5432")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	start := time.Now()
	if _, err := d.DialContext(context.Background(), "tcp", "database.internal:5432"); err == nil {
		t.Fatal("handshake without response succeeded")
	}
	if time.Since(start) > time.Second {
		t.Fatal("handshake timeout not enforced")
	}
}
