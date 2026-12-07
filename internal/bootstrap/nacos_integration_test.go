package bootstrap

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nexxus-io/keel/foundation/config"
	"github.com/nexxus-io/keel/foundation/config/nacos"
	"github.com/nexxus-io/keel/foundation/postgres"
	"github.com/nexxus-io/keel/internal/testsupport/pgtest"
)

// This optional integration test writes and deletes a random configuration in
// an explicitly supplied disposable local Nacos server. Never point it at an
// existing Nacos deployment. pgtest.Open creates a separate temporary database.
func TestRealNacosBeforePostgresInitialization(t *testing.T) {
	rawURL := os.Getenv("KEEL_TEST_NACOS_URL")
	if rawURL == "" {
		t.Skip("set KEEL_TEST_NACOS_URL to a disposable local Nacos server")
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		t.Fatal("Nacos test URL must be an HTTP origin")
	}
	ip := net.ParseIP(u.Hostname())
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	if err != nil || ip == nil || !ip.IsLoopback() || port < 1 || port > 64535 {
		t.Fatal("Nacos test URL must use a loopback IP and an eligible port")
	}
	pool := pgtest.Open(t)
	dbURL, err := url.Parse(os.Getenv("KEEL_TEST_DATABASE_URL"))
	if err != nil || (dbURL.Scheme != "postgres" && dbURL.Scheme != "postgresql") {
		t.Skip("dedicated PostgreSQL test DSN must be a URL")
	}
	dbURL.Path = "/" + pool.Config().ConnConfig.Database
	parsed, err := pgxpool.ParseConfig(dbURL.String())
	if err != nil || parsed.ConnConfig.Database != pool.Config().ConnConfig.Database {
		t.Fatal("test DSN overrides temporary database")
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	dataID := "keel-test-" + hex.EncodeToString(random[:]) + ".json"
	const group = "KEEL_DISPOSABLE_TEST"
	endpoint := rawURL + "/nacos/v1/cs/configs"
	httpClient := &http.Client{Timeout: 10 * time.Second}
	request := func(method string, params url.Values) {
		t.Helper()
		var body io.Reader
		requestURL := endpoint
		if method == http.MethodPost {
			body = strings.NewReader(params.Encode())
		} else {
			requestURL += "?" + params.Encode()
		}
		req, err := http.NewRequestWithContext(context.Background(), method, requestURL, body)
		if err != nil {
			t.Fatal(err)
		}
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			t.Fatalf("disposable Nacos request failed: %v", err)
		}
		defer resp.Body.Close()
		payload, err := io.ReadAll(io.LimitReader(resp.Body, 256))
		if err != nil || resp.StatusCode != http.StatusOK || strings.TrimSpace(string(payload)) != "true" {
			t.Fatalf("Nacos test request failed: HTTP %d", resp.StatusCode)
		}
	}
	username := os.Getenv("KEEL_TEST_NACOS_USERNAME")
	passwordFile := os.Getenv("KEEL_TEST_NACOS_PASSWORD_FILE")
	if (username == "") != (passwordFile == "") {
		t.Fatal("Nacos test username and password file must be supplied together")
	}
	password, accessToken := "", ""
	if username != "" {
		secret, err := os.ReadFile(passwordFile)
		if err != nil {
			t.Fatal("cannot read Nacos test password file")
		}
		password = strings.TrimSpace(string(secret))
		if password == "" {
			t.Fatal("Nacos test password is empty")
		}
		form := url.Values{"username": {username}, "password": {password}}
		resp, err := httpClient.Post(rawURL+"/nacos/v1/auth/login", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
		if err != nil {
			t.Fatal("Nacos test login request failed")
		}
		var result struct {
			AccessToken string `json:"accessToken"`
		}
		decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&result)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || decodeErr != nil || result.AccessToken == "" {
			t.Fatal("Nacos test login failed")
		}
		accessToken = result.AccessToken
	}
	params := url.Values{"dataId": {dataID}, "group": {group}}
	if accessToken != "" {
		params.Set("accessToken", accessToken)
	}
	deleted := false
	t.Cleanup(func() {
		if !deleted {
			request(http.MethodDelete, params)
		}
	})
	payload, err := json.Marshal(config.Settings{ListenAddr: "127.0.0.1:0", ShutdownSeconds: 15, Postgres: []postgres.Config{{Name: "main", DSN: dbURL.String()}, {Name: "reporting", DSN: dbURL.String()}}})
	if err != nil {
		t.Fatal(err)
	}
	publish := url.Values{"dataId": {dataID}, "group": {group}, "content": {string(payload)}}
	if accessToken != "" {
		publish.Set("accessToken", accessToken)
	}
	request(http.MethodPost, publish)
	// Simulate a deployment where the gRPC port is forwarded separately and
	// no longer follows the usual HTTP-port-plus-1000 rule.
	proxyPort := forwardNacosGRPC(t, u.Hostname(), net.JoinHostPort(u.Hostname(), strconv.FormatUint(port+1000, 10)))
	if uint64(proxyPort) == port+1000 {
		t.Fatal("test proxy did not remap the gRPC port")
	}
	source := nacos.Source{Host: u.Hostname(), Port: port, GrpcPort: uint64(proxyPort), Scheme: "http", Group: group, DataID: dataID, Username: username, Password: password, CacheDir: filepath.Join(t.TempDir(), "private")}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	opened := false
	cfg, pools, err := loadAndOpen(ctx, "", "", []config.Source{source}, func(ctx context.Context, configs []postgres.Config) (*postgres.Pools, error) {
		opened = true
		if len(configs) != 2 || configs[0].DSN != dbURL.String() || configs[1].DSN != dbURL.String() {
			t.Error("remote data sources not delivered before initialization")
		}
		return postgres.Open(ctx, configs)
	})
	if err != nil {
		t.Fatalf("real Nacos load and pool initialization failed: %v", err)
	}
	defer pools.Close()
	if !opened || cfg.ListenAddr != "127.0.0.1:0" {
		t.Fatal("remote settings were not applied")
	}
	for _, name := range []string{"main", "reporting"} {
		p, err := pools.Get(name)
		if err != nil {
			t.Fatal(err)
		}
		var database string
		if err := p.QueryRow(ctx, "SELECT current_database()").Scan(&database); err != nil || database != pool.Config().ConnConfig.Database {
			t.Fatalf("%s connected to an unexpected database: %v", name, err)
		}
	}
	// Exercise the actual command's environment parsing, including the mapped
	// gRPC port, against the disposable database obtained from Nacos.
	for key, value := range map[string]string{
		"KEEL_NACOS_HOST":      u.Hostname(),
		"KEEL_NACOS_PORT":      strconv.FormatUint(port, 10),
		"KEEL_NACOS_GRPC_PORT": strconv.Itoa(proxyPort),
		"KEEL_NACOS_DATA_ID":   dataID,
		"KEEL_NACOS_GROUP":     group,
		"KEEL_NACOS_USERNAME":  username,
		"KEEL_NACOS_PASSWORD":  password,
		"KEEL_NACOS_CACHE_DIR": filepath.Join(t.TempDir(), "runtime-private"),
		"KEEL_NACOS_NAMESPACE": "",
		"KEEL_NACOS_SCHEME":    "http",
		"KEEL_NACOS_CA_FILE":   "",
		"KEEL_NACOS_CERT_FILE": "",
		"KEEL_NACOS_KEY_FILE":  "",
		"KEEL_CONFIG_FILE":     "",
		"KEEL_POSTGRES_DSN":    "",
		"KEEL_LISTEN_ADDR":     "",
	} {
		t.Setenv(key, value)
	}
	previousArgs := os.Args
	os.Args = []string{"keel", "migrate-identity"}
	t.Cleanup(func() { os.Args = previousArgs })
	if err := Run(); err != nil {
		t.Fatalf("runtime failed to migrate using real Nacos settings: %v", err)
	}
	var identityExists bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('identity.accounts') IS NOT NULL`).Scan(&identityExists); err != nil || !identityExists {
		t.Fatalf("runtime did not use the configured temporary database: %v", err)
	}
	if username != "" {
		invalid := source
		invalid.Password += "-incorrect"
		failedOpen := false
		_, _, badErr := loadAndOpen(ctx, "", "", []config.Source{invalid}, func(context.Context, []postgres.Config) (*postgres.Pools, error) {
			failedOpen = true
			return &postgres.Pools{}, nil
		})
		if badErr == nil || failedOpen {
			t.Fatal("bad Nacos credentials unexpectedly opened a database")
		}
	}
	// A syntactically valid but ambiguous snapshot must fail before opening
	// any source, including when an explicit local override is supplied.
	publish.Set("content", `{"postgres":[{"name":"main","dsn":"postgres://unused/one","dsn":"postgres://unused/two"}]}`)
	request(http.MethodPost, publish)
	opened = false
	_, _, err = loadAndOpen(ctx, "", "postgres://unused/override", []config.Source{source}, func(context.Context, []postgres.Config) (*postgres.Pools, error) {
		opened = true
		return &postgres.Pools{}, nil
	})
	if err == nil || !strings.Contains(err.Error(), "violates configuration syntax") || opened {
		t.Fatalf("ambiguous Nacos configuration was not rejected by validation before opening a database: %v", err)
	}
	request(http.MethodDelete, params)
	deleted = true
	opened = false
	_, _, err = loadAndOpen(ctx, "", "", []config.Source{source}, func(context.Context, []postgres.Config) (*postgres.Pools, error) {
		opened = true
		return &postgres.Pools{}, nil
	})
	if err == nil || opened {
		t.Fatal("missing remote config fell back to stale cache or opened a database")
	}
}

// forwardNacosGRPC stays on loopback and is stopped after the test. It forwards
// bytes unchanged; it does not proxy or inspect the Nacos protocol.
func forwardNacosGRPC(t *testing.T, host, target string) int {
	t.Helper()
	listener, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	active := map[net.Conn]bool{}
	var workers sync.WaitGroup
	acceptDone := make(chan struct{})
	workers.Add(1)
	go func() {
		defer close(acceptDone)
		defer workers.Done()
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			active[client] = true
			mu.Unlock()
			workers.Add(1)
			go func() {
				defer workers.Done()
				defer func() { mu.Lock(); delete(active, client); mu.Unlock(); client.Close() }()
				upstream, err := net.DialTimeout("tcp", target, 3*time.Second)
				if err != nil {
					return
				}
				defer upstream.Close()
				finished := make(chan struct{})
				go func() { _, _ = io.Copy(upstream, client); upstream.Close(); close(finished) }()
				_, _ = io.Copy(client, upstream)
				client.Close()
				<-finished
			}()
		}
	}()
	t.Cleanup(func() {
		listener.Close()
		<-acceptDone
		mu.Lock()
		for conn := range active {
			conn.Close()
		}
		mu.Unlock()
		workers.Wait()
	})
	return listener.Addr().(*net.TCPAddr).Port
}
