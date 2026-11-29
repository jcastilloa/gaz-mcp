package sql

import (
	sshInfra "github.com/jcastillo/gaz-mcp/platform/ssh"
	configDomain "github.com/jcastillo/gaz-mcp/shared/config/domain"
)

func newSSHDialer(cfg *configDomain.SSHConfig, address string) (*sshInfra.Dialer, error) {
	if cfg == nil {
		return nil, nil
	}
	return sshInfra.New(*cfg, address)
}
