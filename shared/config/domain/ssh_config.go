package domain

import (
	"fmt"
	"strings"
	"time"
)

// SSHConfig enables an embedded SSH connection to an environment's bastion.
type SSHConfig struct {
	Host       string        `json:"host"`
	Port       int           `json:"port"`
	User       string        `json:"user"`
	PrivateKey string        `json:"private_key"`
	Passphrase string        `json:"-"`
	KnownHosts string        `json:"known_hosts"`
	Timeout    time.Duration `json:"timeout"`
}

func (c *SSHConfig) SetDefaults() {
	if c.Port == 0 {
		c.Port = 22
	}
	if c.Timeout == 0 {
		c.Timeout = 15 * time.Second
	}
	if c.KnownHosts == "" {
		c.KnownHosts = "~/.ssh/known_hosts"
	}
}

func (c SSHConfig) Validate() error {
	if c.Host == "" || c.User == "" || strings.TrimSpace(c.PrivateKey) == "" {
		return fmt.Errorf("SSH requires host, user and private_key")
	}
	if c.Port < 1 || c.Port > 65535 || c.Timeout <= 0 {
		return fmt.Errorf("invalid SSH port or timeout")
	}
	if strings.TrimSpace(c.KnownHosts) == "" {
		return fmt.Errorf("SSH known_hosts must not be empty")
	}
	return nil
}
