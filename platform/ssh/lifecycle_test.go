package ssh

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/jcastillo/gaz-mcp/internal/sshtest"
)

func TestCloseCancelsPendingHandshake(t *testing.T) {
	s := sshtest.New(t, nil)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	s.Config.Port = l.Addr().(*net.TCPAddr).Port
	s.Config.Timeout = 5 * time.Second
	d, err := New(s.Config, "db.internal:5432")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	finished := make(chan error, 1)
	go func() {
		_, err := d.DialContext(context.Background(), "tcp", "db.internal:5432")
		finished <- err
	}()
	if err := l.(*net.TCPListener).SetDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	raw, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()

	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-finished:
		if !errors.Is(err, net.ErrClosed) {
			t.Fatalf("dial error = %v, want net.ErrClosed", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Close did not cancel the pending handshake")
	}
}
