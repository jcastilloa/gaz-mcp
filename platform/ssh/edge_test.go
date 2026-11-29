package ssh

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/jcastillo/gaz-mcp/internal/sshtest"
	configDomain "github.com/jcastillo/gaz-mcp/shared/config/domain"
	cryptoSSH "golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func TestForwardedConnectionDeadlines(t *testing.T) {
	channel, remote := net.Pipe()
	defer remote.Close()
	conn := withDeadlines(channel)
	defer conn.Close()
	if err := conn.SetReadDeadline(time.Now().Add(10 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 1)
	if _, err := conn.Read(b); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("read timeout=%v", err)
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = remote.Write([]byte("x")) }()
	if _, err := io.ReadFull(conn, b); err != nil || b[0] != 'x' {
		t.Fatalf("cleared deadline: %q %v", b, err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := remote.Read(b); err == nil {
		t.Fatal("close did not close underlying channel")
	}
}

func TestDialerEncryptedPrivateKey(t *testing.T) {
	s := sshtest.New(t, nil)
	key, err := os.ReadFile(s.Config.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	privateKey, err := cryptoSSH.ParseRawPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	block, err := cryptoSSH.MarshalPrivateKeyWithPassphrase(privateKey, "test", []byte("secret-pass"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.Config.PrivateKey, pem.EncodeToMemory(block), 0600); err != nil {
		t.Fatal(err)
	}
	s.Config.Passphrase = "secret-pass"
	d, err := New(s.Config, "database.internal:5432")
	if err != nil {
		t.Fatal(err)
	}
	d.Close()
	s.Config.Passphrase = "wrong"
	if _, err := New(s.Config, "database.internal:5432"); err == nil {
		t.Fatal("wrong passphrase accepted")
	}
}

func TestDialerRejectsChangedHostKey(t *testing.T) {
	s := sshtest.New(t, nil)
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := cryptoSSH.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	address := net.JoinHostPort(s.Config.Host, strconv.Itoa(s.Config.Port))
	if err := os.WriteFile(s.Config.KnownHosts, []byte(knownhosts.Line([]string{address}, signer.PublicKey())+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	d, err := New(s.Config, "database.internal:5432")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.DialContext(context.Background(), "tcp", "database.internal:5432"); err == nil {
		t.Fatal("changed host key accepted")
	}
}

func TestDialerValidation(t *testing.T) {
	s := sshtest.New(t, nil)
	tests := []struct {
		name   string
		change func(*configDomain.SSHConfig)
		target string
	}{
		{"missing host", func(c *configDomain.SSHConfig) { c.Host = "" }, "db:5432"},
		{"invalid port", func(c *configDomain.SSHConfig) { c.Port = -1 }, "db:5432"},
		{"negative timeout", func(c *configDomain.SSHConfig) { c.Timeout = -time.Second }, "db:5432"},
		{"missing key", func(c *configDomain.SSHConfig) { c.PrivateKey = "/nonexistent/key" }, "db:5432"},
		{"missing known hosts", func(c *configDomain.SSHConfig) { c.KnownHosts = "/nonexistent/hosts" }, "db:5432"},
		{"bad destination", func(c *configDomain.SSHConfig) {}, "db"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := s.Config
			tt.change(&cfg)
			if _, err := New(cfg, tt.target); err == nil {
				t.Fatal("invalid config accepted")
			}
		})
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	if path, err := expandHome("~/.ssh/key"); err != nil || path != filepath.Join(home, ".ssh/key") {
		t.Fatalf("expand home: %q %v", path, err)
	}
	if path, err := expandHome("~"); err != nil || path != home {
		t.Fatalf("expand home: %q %v", path, err)
	}
}
