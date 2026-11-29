package domain

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type EnvironmentConfig struct {
	Engine   string
	Host     string
	Port     int
	User     string
	Password string     `json:"-"`
	SSH      *SSHConfig `json:"ssh,omitempty"`
}

func (c EnvironmentConfig) IsPostgres() bool {
	engine := strings.ToLower(strings.TrimSpace(c.Engine))
	return engine == "postgres" || engine == "postgresql"
}

func (c EnvironmentConfig) MySQLAddress() string {
	return c.addressWithDefaultPort(3306)
}

func (c EnvironmentConfig) PostgresAddress() string {
	return c.addressWithDefaultPort(5432)
}

func (c EnvironmentConfig) addressWithDefaultPort(defaultPort int) string {
	host, port := c.Host, c.Port
	if host == "" {
		host = "127.0.0.1"
	}
	if port <= 0 {
		port = defaultPort
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

func (c EnvironmentConfig) DSN() string {
	if c.IsPostgres() {
		connectionURL := url.URL{
			Scheme: "postgres",
			User:   url.UserPassword(c.User, "***"),
			Host:   c.PostgresAddress(),
			Path:   "/",
		}
		query := connectionURL.Query()
		query.Set("sslmode", "disable")
		connectionURL.RawQuery = query.Encode()
		return connectionURL.String()
	}
	return fmt.Sprintf("%s:%s@tcp(%s)/?parseTime=true", c.User, c.Password, c.MySQLAddress())
}

func (c EnvironmentConfig) PostgresDSN(database string) string {
	connectionURL := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(c.User, c.Password),
		Host:   c.PostgresAddress(),
		Path:   "/" + database,
	}
	query := connectionURL.Query()
	query.Set("sslmode", "disable")
	connectionURL.RawQuery = query.Encode()
	return connectionURL.String()
}

// JenkinsEnvironmentConfig holds connection details for a Jenkins instance.
type JenkinsEnvironmentConfig struct {
	URL      string        // Jenkins base URL, e.g. https://jenkins.example.com
	User     string        // Jenkins username for API auth
	APIKey   string        // API key or password — hidden in logs and JSON output
	Timeout  time.Duration // HTTP client timeout
	Insecure bool          // Allow self-signed TLS certificates
	SSH      *SSHConfig    // Optional SSH bastion for this environment
}

// MarshalJSON masks the APIKey for safe logging.
func (c JenkinsEnvironmentConfig) MarshalJSON() ([]byte, error) {
	return []byte(fmt.Sprintf(
		`{"url":%q,"user":%q,"api_key":"****","timeout":%q,"insecure":%v}`,
		c.URL, c.User, c.Timeout.String(), c.Insecure,
	)), nil
}

// SnapshotConfig holds settings for the automatic backup/versioning system.
type SnapshotConfig struct {
	Enabled     bool   // Enable snapshot capture on writes
	DBPath      string // SQLite database file path
	MaxVersions int    // Max versions to keep per object (0 = unlimited)
	AutoPrune   bool   // Automatically prune old versions after each write
}
