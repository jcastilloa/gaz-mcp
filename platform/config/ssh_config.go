package config

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	configDomain "github.com/jcastillo/gaz-mcp/shared/config/domain"
	"github.com/spf13/viper"
)

var connectionPlaceholder = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

func expandConnectionValue(value string) string {
	return connectionPlaceholder.ReplaceAllStringFunc(value, func(placeholder string) string {
		return os.Getenv(placeholder[2 : len(placeholder)-1])
	})
}

func loadSSHConfigs(v *viper.Viper, group string) (map[string]*configDomain.SSHConfig, error) {
	configs := make(map[string]*configDomain.SSHConfig)
	for name, raw := range v.GetStringMap(group) {
		env, _ := raw.(map[string]any)
		block, exists := env["ssh"]
		if !exists {
			continue
		}
		prefix := group + "." + name + ".ssh"
		fields, ok := block.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s must be a mapping", prefix)
		}
		cfg, err := parseSSHBlock(v, prefix, fields)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", prefix, err)
		}
		configs[name] = cfg
	}
	return configs, nil
}

func parseSSHBlock(v *viper.Viper, prefix string, fields map[string]any) (*configDomain.SSHConfig, error) {
	cfg := &configDomain.SSHConfig{}
	cfg.SetDefaults()
	keys := []string{"host", "user", "private_key", "passphrase", "known_hosts", "port", "timeout"}
	for key := range fields {
		if !slices.Contains(keys, key) {
			return nil, fmt.Errorf("unknown field %q", key)
		}
	}
	for _, key := range keys {
		raw, exists := fields[key]
		if value := v.Get(prefix + "." + key); value != nil {
			raw, exists = value, true
		}
		if exists {
			if err := setSSHField(cfg, key, raw); err != nil {
				return nil, err
			}
		}
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func setSSHField(cfg *configDomain.SSHConfig, key string, raw any) error {
	if key == "port" {
		port, err := strconv.Atoi(fmt.Sprint(raw))
		// A fractional YAML number must not silently become an integer.
		switch raw.(type) {
		case string, int, int64, uint64:
		default:
			return fmt.Errorf("port must be an integer")
		}
		if err != nil || port < 1 || port > 65535 {
			return fmt.Errorf("port must be between 1 and 65535")
		}
		cfg.Port = port
		return nil
	}
	value, ok := raw.(string)
	if !ok {
		return fmt.Errorf("%s must be a string", key)
	}
	switch key {
	case "host":
		cfg.Host = strings.TrimSpace(value)
	case "user":
		cfg.User = strings.TrimSpace(value)
	case "private_key":
		cfg.PrivateKey = expandConnectionValue(value)
	case "known_hosts":
		cfg.KnownHosts = expandConnectionValue(value)
	case "passphrase":
		cfg.Passphrase = expandConnectionValue(value)
	case "timeout":
		timeout, err := time.ParseDuration(value)
		if err != nil || timeout <= 0 {
			return fmt.Errorf("timeout must be a positive duration (e.g. 15s)")
		}
		cfg.Timeout = timeout
	}
	return nil
}
