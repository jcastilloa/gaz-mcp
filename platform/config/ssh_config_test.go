package config

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/spf13/viper"
)

func TestSSHConfigurationPerEnvironment(t *testing.T) {
	t.Setenv("SSH_TEST_PASSPHRASE", "private-passphrase")
	t.Setenv("SQL_TEST_PASSWORD", "db-secret")
	t.Setenv("JENKINS_TEST_TOKEN", "api-secret")
	v := viper.New()
	v.SetConfigType("yaml")
	err := v.ReadConfig(strings.NewReader(`
environments:
  private:
    engine: postgres
    host: database.internal
    password: "${SQL_TEST_PASSWORD}"
    ssh:
      host: bastion.example.com
      user: deploy
      private_key: ~/.ssh/id_ed25519
      passphrase: "${SSH_TEST_PASSPHRASE}"
  direct:
    engine: mysql
jenkins:
  private:
    url: https://jenkins.internal
    api_key: "${JENKINS_TEST_TOKEN}"
    ssh:
      host: bastion.example.com
      port: 2222
      user: deploy
      private_key: ~/.ssh/jenkins
      known_hosts: ~/.ssh/production_hosts
      timeout: 5s
`))
	if err != nil {
		t.Fatal(err)
	}
	repo, err := newViperRepository(v)
	if err != nil {
		t.Fatal(err)
	}
	cfg := repo.Environments()["private"]
	if cfg.SSH == nil {
		t.Fatal("SSH block was not loaded")
	}
	if cfg.SSH.Host != "bastion.example.com" || cfg.SSH.Port != 22 || cfg.SSH.Timeout != 15*time.Second || cfg.SSH.KnownHosts != "~/.ssh/known_hosts" {
		t.Fatalf("unexpected SSH defaults: %+v", cfg.SSH)
	}
	if cfg.SSH.Passphrase != "private-passphrase" || cfg.Password != "db-secret" {
		t.Fatal("secret environment variables were not expanded")
	}
	if repo.Environments()["direct"].SSH != nil {
		t.Fatal("direct environments must not enable SSH")
	}
	jc := repo.JenkinsEnvironments()["private"]
	if jc.SSH == nil || jc.SSH.Port != 2222 || jc.SSH.Timeout != 5*time.Second || jc.SSH.KnownHosts != "~/.ssh/production_hosts" || jc.APIKey != "api-secret" {
		t.Fatalf("unexpected Jenkins SSH configuration: %+v", jc)
	}
	serialized, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(serialized), "private-passphrase") || strings.Contains(string(serialized), "db-secret") {
		t.Fatal("configuration JSON leaks secrets")
	}
}

func TestSSHValidationRejectsMalformedBlocks(t *testing.T) {
	for _, block := range []string{
		`null`, `true`, `"bastion"`, `[]`, `{}`, `{host: bastion}`, `{host: bastion, user: deploy}`,
		`{host: bastion, user: deploy, private_key: key, port: -1}`,
		`{host: bastion, user: deploy, private_key: key, port: 65536}`,
		`{host: bastion, user: deploy, private_key: key, port: invalid}`,
		`{host: bastion, user: deploy, private_key: key, timeout: invalid}`,
		`{host: bastion, user: deploy, private_key: key, timeout: 0s}`,
		`{host: bastion, user: deploy, private_key: key, port: 22.5}`,
		`{host: bastion, user: deploy, private_key: key, timeout: 15}`,
		`{host: bastion, user: deploy, private_key: key, timeuot: 15s}`,
		`{host: bastion, user: deploy, private_key: key, known_hosts: ""}`,
	} {
		for _, group := range []string{"environments", "jenkins"} {
			t.Run(group+block, func(t *testing.T) {
				v := viper.New()
				v.SetConfigType("yaml")
				if err := v.ReadConfig(strings.NewReader(group + ":\n  private:\n    ssh: " + block + "\n")); err != nil {
					t.Fatal(err)
				}
				if _, err := newViperRepository(v); err == nil {
					t.Fatal("expected invalid SSH configuration to be rejected")
				}
			})
		}
	}
}

func TestConnectionSecretsPreserveLiteralDollarSigns(t *testing.T) {
	t.Setenv("TEST_DB_VALUE", "expanded")
	v := viper.New()
	v.SetConfigType("yaml")
	if err := v.ReadConfig(strings.NewReader(`
environments:
  private:
    password: 'literal$TEST_DB_VALUE-${TEST_DB_VALUE}'
jenkins:
  private:
    api_key: 'token$TEST_DB_VALUE'
`)); err != nil {
		t.Fatal(err)
	}
	r := &ViperRepository{v: v}
	if got := r.Environments()["private"].Password; got != "literal$TEST_DB_VALUE-expanded" {
		t.Fatal("SQL password must preserve unbraced dollar signs")
	}
	if got := r.JenkinsEnvironments()["private"].APIKey; got != "token$TEST_DB_VALUE" {
		t.Fatal("Jenkins API key must preserve literal dollar signs")
	}
}

func TestSSHConfigSupportsEnvironmentOverrides(t *testing.T) {
	t.Setenv("ENVIRONMENTS_PRIVATE_SSH_HOST", "override.example.com")
	v := viper.New()
	v.AutomaticEnv()
	v.SetConfigType("yaml")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	if err := v.ReadConfig(strings.NewReader("environments:\n  private:\n    ssh:\n      host: original\n      user: deploy\n      private_key: key\n")); err != nil {
		t.Fatal(err)
	}
	r, err := newViperRepository(v)
	if err != nil {
		t.Fatal(err)
	}
	cfg := r.Environments()["private"].SSH
	if cfg == nil || cfg.Host != "override.example.com" {
		t.Fatalf("SSH environment override not applied: %+v", cfg)
	}
}
