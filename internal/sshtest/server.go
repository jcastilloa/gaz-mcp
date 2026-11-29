// Package sshtest provides an in-process SSH bastion for integration tests.
package sshtest

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	configDomain "github.com/jcastillo/gaz-mcp/shared/config/domain"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

type Server struct {
	Config  configDomain.SSHConfig
	mu      sync.Mutex
	conns   []net.Conn
	closed  bool
	Targets chan string
}

func New(t *testing.T, routes map[string]string) *Server {
	t.Helper()
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(meta ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if meta.User() != "deploy" || string(key.Marshal()) != string(signer.PublicKey().Marshal()) {
			return nil, fmt.Errorf("unauthorized")
		}
		return nil, nil
	}}
	cfg.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	block, err := ssh.MarshalPrivateKey(privateKey, "integration")
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(dir, "id_ed25519")
	hostsPath := filepath.Join(dir, "known_hosts")
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(block), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hostsPath, []byte(knownhosts.Line([]string{listener.Addr().String()}, signer.PublicKey())+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	host, portText, _ := net.SplitHostPort(listener.Addr().String())
	port, _ := strconv.Atoi(portText)
	s := &Server{Config: configDomain.SSHConfig{Host: host, Port: port, User: "deploy", PrivateKey: keyPath, KnownHosts: hostsPath, Timeout: time.Second}, Targets: make(chan string, 100)}
	t.Cleanup(func() {
		listener.Close()
		s.mu.Lock()
		s.closed = true
		for _, c := range s.conns {
			c.Close()
		}
		s.mu.Unlock()
	})
	go func() {
		for {
			c, err := listener.Accept()
			if err != nil {
				return
			}
			s.mu.Lock()
			if s.closed {
				s.mu.Unlock()
				c.Close()
				return
			}
			s.conns = append(s.conns, c)
			s.mu.Unlock()
			go s.serve(c, cfg, routes)
		}
	}()
	return s
}

func (s *Server) Disconnect() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.conns {
		c.Close()
	}
}

func (s *Server) serve(c net.Conn, cfg *ssh.ServerConfig, routes map[string]string) {
	defer c.Close()
	conn, channels, requests, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		return
	}
	defer conn.Close()
	go ssh.DiscardRequests(requests)
	for channel := range channels {
		if channel.ChannelType() != "direct-tcpip" {
			channel.Reject(ssh.UnknownChannelType, "unsupported")
			continue
		}
		var request struct {
			Host       string
			Port       uint32
			Origin     string
			OriginPort uint32
		}
		if ssh.Unmarshal(channel.ExtraData(), &request) != nil {
			channel.Reject(ssh.ConnectionFailed, "bad request")
			continue
		}
		target := net.JoinHostPort(request.Host, strconv.Itoa(int(request.Port)))
		select {
		case s.Targets <- target:
		default:
		}
		address, ok := routes[target]
		if !ok {
			channel.Reject(ssh.Prohibited, "target not allowed")
			continue
		}
		remote, err := net.DialTimeout("tcp", address, time.Second)
		if err != nil {
			channel.Reject(ssh.ConnectionFailed, "unreachable")
			continue
		}
		stream, reqs, err := channel.Accept()
		if err != nil {
			remote.Close()
			continue
		}
		go ssh.DiscardRequests(reqs)
		go func() {
			defer stream.Close()
			defer remote.Close()
			go func() { io.Copy(stream, remote); stream.Close() }()
			io.Copy(remote, stream)
		}()
	}
}
