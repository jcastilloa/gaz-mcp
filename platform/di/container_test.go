package di

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jcastillo/gaz-mcp/internal/sshtest"

	jenkinsDomain "github.com/jcastillo/gaz-mcp/mcp/domain/jenkins"
	sqlInfra "github.com/jcastillo/gaz-mcp/platform/mcp/sql"
	configDomain "github.com/jcastillo/gaz-mcp/shared/config/domain"
)

func TestContainerClosesJenkinsSSHTunnel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Jenkins", "2.500")
		w.Write([]byte(`{"jobs":[]}`))
	}))
	defer server.Close()
	bastion := sshtest.New(t, map[string]string{"jenkins.internal:80": strings.TrimPrefix(server.URL, "http://")})
	c, err := New(nil, "gaz-mcp", configDomain.ServiceConfig{}, nil, map[string]configDomain.JenkinsEnvironmentConfig{"private": {URL: "http://jenkins.internal", SSH: &bastion.Config}}, configDomain.SnapshotConfig{}, configDomain.ImageGenerationConfig{}, "test").Build()
	if err != nil {
		t.Fatal(err)
	}
	repo := (*c).Get("mcp.jenkins.repo.private").(interface {
		Info(context.Context) (*jenkinsDomain.JenkinsInfo, error)
	})
	if err := (*c).Delete(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := repo.Info(ctx); err == nil {
		t.Fatal("container deletion left SSH connection usable")
	}
}

func TestBuildSelectsPostgresRepositoryForPostgresqlEngine(t *testing.T) {
	container, err := New(
		nil,
		"gaz-mcp",
		configDomain.ServiceConfig{},
		map[string]configDomain.EnvironmentConfig{
			"repit": {Engine: "postgresql"},
		},
		nil,
		configDomain.SnapshotConfig{Enabled: false},
		configDomain.ImageGenerationConfig{},
		"test",
	).Build()
	if err != nil {
		t.Fatalf("build container: %v", err)
	}
	t.Cleanup(func() { _ = (*container).Delete() })

	repository := (*container).Get("mcp.sql.repo.repit")
	if _, ok := repository.(*sqlInfra.PostgresRepository); !ok {
		t.Fatalf("repository type = %T, want *PostgresRepository", repository)
	}
}
