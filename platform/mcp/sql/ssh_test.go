package sql

import (
	"context"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jcastillo/gaz-mcp/internal/sshtest"
	configDomain "github.com/jcastillo/gaz-mcp/shared/config/domain"
)

func TestSQLRepositoriesUseSSHDestination(t *testing.T) {
	for _, engine := range []string{"mysql", "postgres"} {
		t.Run(engine, func(t *testing.T) {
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
					c.Close()
				}
			}()
			port := 3306
			if engine == "postgres" {
				port = 5432
			}
			targetAddress := net.JoinHostPort("database.internal", strconv.Itoa(port))
			s := sshtest.New(t, map[string]string{targetAddress: listener.Addr().String()})
			cfg := configDomain.EnvironmentConfig{Host: "database.internal", User: "reader", SSH: &s.Config}
			var repo interface{ Ping(context.Context) error }
			if engine == "mysql" {
				repo, err = NewMySQLRepository(cfg)
			} else {
				repo, err = NewPostgresRepository(cfg)
			}
			if err != nil {
				t.Fatal(err)
			}
			closer, ok := repo.(interface{ Close() error })
			if !ok {
				t.Fatal("repository must close its pools and SSH connection")
			}
			defer closer.Close()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if pg, ok := repo.(*PostgresRepository); ok {
				if _, err := pg.getDB("app"); err != nil {
					t.Fatal(err)
				}
			}
			_ = repo.Ping(ctx) // Endpoint closes before the SQL handshake; only routing is under test.
			select {
			case target := <-s.Targets:
				if target != targetAddress {
					t.Fatalf("target = %s, want %s", target, targetAddress)
				}
			default:
				t.Fatal("SQL driver bypassed SSH")
			}
		})
	}
}

func TestSQLRepositoriesRejectInvalidSSHWithoutConnecting(t *testing.T) {
	cfg := configDomain.EnvironmentConfig{SSH: &configDomain.SSHConfig{Host: "bastion", User: "deploy", PrivateKey: "/nonexistent/key"}}
	if _, err := NewMySQLRepository(cfg); err == nil || !strings.Contains(err.Error(), "SSH") {
		t.Fatalf("mysql SSH validation: %v", err)
	}
	if _, err := NewPostgresRepository(cfg); err == nil || !strings.Contains(err.Error(), "SSH") {
		t.Fatalf("postgres SSH validation: %v", err)
	}
}
