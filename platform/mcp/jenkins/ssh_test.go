package jenkins

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jcastillo/gaz-mcp/internal/sshtest"
	configDomain "github.com/jcastillo/gaz-mcp/shared/config/domain"
)

func TestJenkinsUsesSSHAndPreservesHostnameAndTLS(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "jenkins.internal" || r.TLS.ServerName != "jenkins.internal" {
			t.Errorf("Host=%q, SNI=%q", r.Host, r.TLS.ServerName)
		}
		user, pass, ok := r.BasicAuth()
		if !ok || user != "automation" || pass != "token" {
			t.Error("missing Jenkins authentication")
		}
		w.Header().Set("X-Jenkins", "2.500")
		if strings.Contains(r.URL.Path, "consoleText") {
			fmt.Fprint(w, "build log")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"jobs":[],"quietingDown":false}`)
	}))
	defer server.Close()
	s := sshtest.New(t, map[string]string{"jenkins.internal:443": strings.TrimPrefix(server.URL, "https://")})
	cfg := configDomain.JenkinsEnvironmentConfig{URL: "https://jenkins.internal", User: "automation", APIKey: "token", Insecure: true, SSH: &s.Config}
	repo, err := NewRepository(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if _, err := repo.Info(context.Background()); err != nil {
		t.Fatal(err)
	}
	log, err := repo.rawGet(context.Background(), "/job/test/1/consoleText")
	if err != nil || log != "build log" {
		t.Fatalf("raw log=%q, %v", log, err)
	}
	cfg.Insecure = false
	if _, err := NewRepository(cfg); err == nil {
		t.Fatal("SSH must not disable TLS certificate validation")
	}
}

func TestJenkinsSSHRejectsRedirectToDifferentSchemeOnSamePort(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://jenkins.internal:80/api/json", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	s := sshtest.New(t, map[string]string{"jenkins.internal:80": strings.TrimPrefix(server.URL, "http://")})
	cfg := configDomain.JenkinsEnvironmentConfig{URL: "http://jenkins.internal", SSH: &s.Config}
	if _, err := NewRepository(cfg); err == nil || !strings.Contains(err.Error(), "redirect outside the configured Jenkins origin") {
		t.Fatalf("init error = %v, want origin restriction", err)
	}
}
