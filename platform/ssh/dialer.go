// Package ssh implements embedded, destination-restricted SSH forwarding.
package ssh

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	configDomain "github.com/jcastillo/gaz-mcp/shared/config/domain"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

type Dialer struct {
	address  string
	target   string
	config   *ssh.ClientConfig
	timeout  time.Duration
	gate     chan struct{}
	mu       sync.Mutex
	client   *ssh.Client
	lifetime context.Context
	shutdown context.CancelFunc
}

func New(cfg configDomain.SSHConfig, target string) (*Dialer, error) {
	cfg.SetDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	host, port, err := net.SplitHostPort(target)
	number, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || host == "" || portErr != nil || number == 0 {
		return nil, fmt.Errorf("invalid SSH destination %q", target)
	}
	keyPath, err := expandHome(cfg.PrivateKey)
	if err != nil {
		return nil, err
	}
	key, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("read SSH private key: %w", err)
	}
	var signer ssh.Signer
	if cfg.Passphrase != "" {
		signer, err = ssh.ParsePrivateKeyWithPassphrase(key, []byte(cfg.Passphrase))
	} else {
		signer, err = ssh.ParsePrivateKey(key)
	}
	if err != nil {
		return nil, fmt.Errorf("parse SSH private key: %w", err)
	}
	hostsPath, err := expandHome(cfg.KnownHosts)
	if err != nil {
		return nil, err
	}
	callback, err := knownhosts.New(hostsPath)
	if err != nil {
		return nil, fmt.Errorf("read SSH known_hosts: %w", err)
	}
	lifetime, shutdown := context.WithCancel(context.Background())
	return &Dialer{
		lifetime: lifetime,
		shutdown: shutdown,
		address:  net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)),
		target:   target,
		timeout:  cfg.Timeout,
		gate:     make(chan struct{}, 1),
		config: &ssh.ClientConfig{
			User:            cfg.User,
			Auth:            []ssh.AuthMethod{ssh.PublicKeys(signer)},
			HostKeyCallback: callback,
		},
	}, nil
}

func expandHome(path string) (string, error) {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("SSH home directory: %w", err)
	}
	if path == "~" {
		return home, nil
	}
	return filepath.Join(home, path[2:]), nil
}

func (d *Dialer) DialContext(ctx context.Context, network, address string) (_ net.Conn, err error) {
	if d.lifetime.Err() != nil {
		return nil, net.ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if network != "tcp" || address != d.target {
		return nil, fmt.Errorf("SSH destination not allowed")
	}
	ctx, cancel := context.WithTimeout(ctx, d.timeout)
	stop := context.AfterFunc(d.lifetime, cancel)
	defer func() {
		stop()
		cancel()
		if err != nil && d.lifetime.Err() != nil {
			err = net.ErrClosed
		}
	}()
	client, err := d.getClient(ctx)
	if err != nil {
		return nil, err
	}
	conn, err := client.DialContext(ctx, "tcp", address)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			// SSH cannot cancel a pending channel-open request independently.
			d.discard(client)
			_ = client.Close()
		}
		return nil, fmt.Errorf("SSH forward: %w", err)
	}
	return withDeadlines(conn), nil
}

func (d *Dialer) getClient(ctx context.Context) (*ssh.Client, error) {
	select {
	case d.gate <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-d.gate }()
	d.mu.Lock()
	if d.lifetime.Err() != nil {
		d.mu.Unlock()
		return nil, net.ErrClosed
	}
	client := d.client
	d.mu.Unlock()
	if client != nil {
		return client, nil
	}
	client, err := d.connect(ctx)
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	if d.lifetime.Err() != nil {
		d.mu.Unlock()
		client.Close()
		return nil, net.ErrClosed
	}
	d.client = client
	d.mu.Unlock()
	go func() {
		_ = client.Wait()
		d.discard(client)
	}()
	return client, nil
}

func (d *Dialer) discard(client *ssh.Client) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.client == client {
		d.client = nil
	}
}

func (d *Dialer) connect(ctx context.Context) (*ssh.Client, error) {
	raw, err := (&net.Dialer{}).DialContext(ctx, "tcp", d.address)
	if err != nil {
		return nil, fmt.Errorf("connect SSH bastion: %w", err)
	}
	deadline, _ := ctx.Deadline()
	if err := raw.SetDeadline(deadline); err != nil {
		raw.Close()
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	conn, channels, requests, err := ssh.NewClientConn(raw, d.address, d.config)
	stop()
	if err != nil {
		raw.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("SSH handshake: %w", err)
	}
	if err := ctx.Err(); err != nil {
		conn.Close()
		return nil, err
	}
	if err := raw.SetDeadline(time.Time{}); err != nil {
		conn.Close()
		return nil, err
	}
	return ssh.NewClient(conn, channels, requests), nil
}

func (d *Dialer) Dial(network, address string) (net.Conn, error) {
	return d.DialContext(context.Background(), network, address)
}

func (d *Dialer) DialTimeout(network, address string, timeout time.Duration) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return d.DialContext(ctx, network, address)
}

func (d *Dialer) Close() error {
	d.mu.Lock()
	d.shutdown()
	client := d.client
	d.client = nil
	d.mu.Unlock()
	if client != nil {
		_ = client.Close()
	}
	return nil
}
