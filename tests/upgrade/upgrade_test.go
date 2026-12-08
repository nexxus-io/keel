// Package upgrade verifies version selection with two independent consumer apps.
package upgrade_test

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const originalRoot = "github.com/nexxus-io/keel"
const oldMessage = "identity accounts already exist; bootstrap did not modify them"
const newMessage = "identity already initialized; simulated upgraded policy"

// TestTwoApplicationsUpgradeIndependently packages snapshots of the real
// foundation and platform code into a temporary module proxy. A synthetic
// backwards-compatible platform behavior change distinguishes the releases;
// it is not a real v1.0/v1.1 release or a permissions implementation.
func TestTwoApplicationsUpgradeIndependently(t *testing.T) {
	if testing.Short() {
		t.Skip("module proxy and build integration test")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	simRoot := "example.invalid/keel-sim-" + hex.EncodeToString(nonce[:])
	proxy := filepath.Join(base, "proxy")
	for _, version := range []string{"v1.0.0", "v1.1.0"} {
		writeModule(t, proxy, filepath.Join(root, "foundation"), simRoot+"/foundation", version, simRoot, false)
		writeModule(t, proxy, filepath.Join(root, "platform"), simRoot+"/platform", version, simRoot, version == "v1.1.0")
	}
	proxyURL := (&url.URL{Scheme: "file", Path: filepath.ToSlash(proxy)}).String()
	defaultProxy := strings.TrimSpace(run(t, root, nil, "go", "env", "GOPROXY"))
	sharedCache := strings.TrimSpace(run(t, root, nil, "go", "env", "GOMODCACHE"))
	cachedProxy := (&url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(sharedCache, "cache", "download"))}).String()
	env := []string{"GOWORK=off", "GOTOOLCHAIN=local", "GOSUMDB=off", "GOPRIVATE=", "GONOPROXY=", "GOFLAGS=-modcacherw", "GOMODCACHE=" + filepath.Join(base, "module-cache"), "GOPROXY=" + proxyURL + "," + cachedProxy + "," + defaultProxy}

	alpha := makeConsumer(t, base, "alpha", simRoot)
	beta := makeConsumer(t, base, "beta", simRoot)
	for _, dir := range []string{alpha, beta} {
		run(t, dir, env, "go", "mod", "tidy")
		checkConsumer(t, dir, env, simRoot, "v1.0.0", oldMessage)
	}
	alphaBusiness := read(t, filepath.Join(alpha, "internal", "business", "business.go"))
	betaBusiness := read(t, filepath.Join(beta, "internal", "business", "business.go"))
	run(t, alpha, env, "go", "get", simRoot+"/platform@v1.1.0")
	checkConsumer(t, alpha, env, simRoot, "v1.1.0", newMessage)
	checkConsumer(t, beta, env, simRoot, "v1.0.0", oldMessage)
	run(t, beta, env, "go", "get", simRoot+"/platform@v1.1.0")
	checkConsumer(t, beta, env, simRoot, "v1.1.0", newMessage)
	if !bytes.Equal(alphaBusiness, read(t, filepath.Join(alpha, "internal", "business", "business.go"))) || !bytes.Equal(betaBusiness, read(t, filepath.Join(beta, "internal", "business", "business.go"))) {
		t.Fatal("upgrade changed a consumer's business code")
	}
}

func makeConsumer(t *testing.T, base, name, simRoot string) string {
	t.Helper()
	dir := filepath.Join(base, name)
	write(t, filepath.Join(dir, "go.mod"), fmt.Sprintf("module example.invalid/project/%s\n\ngo 1.26.4\n\nrequire %s/platform v1.0.0\n", name, simRoot))
	write(t, filepath.Join(dir, "main.go"), fmt.Sprintf(`package main
import (
 "context"
 "fmt"
 "net/http"
 "net/http/httptest"
 "%s/foundation/host"
 "%s/platform/identity"
 "example.invalid/project/%s/internal/business"
)
func main() {
 h, err := host.New(&business.Module{}); if err != nil { panic(err) }
 if err := h.Start(context.Background()); err != nil { panic(err) }
 w := httptest.NewRecorder(); h.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/project", nil))
 if w.Code != http.StatusOK || w.Body.String() != business.Name() { panic("custom module failed") }
 if err := h.Stop(context.Background()); err != nil { panic(err) }
 fmt.Println(business.Name()); fmt.Println(identity.ErrAlreadyInitialized)
}
`, simRoot, simRoot, name))
	write(t, filepath.Join(dir, "internal", "business", "business.go"), fmt.Sprintf(`package business
import (
 "context"
 "net/http"
 "github.com/gin-gonic/gin"
 "%s/foundation/module"
)
func Name() string { return %q }
type Module struct{}
func (*Module) Name() string { return "project" }
func (*Module) HTTPPrefix() string { return "/project" }
func (*Module) Requires() []string { return nil }
func (*Module) RegisterRoutes(r module.Router) error {
 return r.Handle(http.MethodGet, "", func(c *gin.Context) { c.String(http.StatusOK, Name()) })
}
func (*Module) Start(context.Context) error { return nil }
func (*Module) Stop(context.Context) error { return nil }
`, simRoot, name+"-custom-business"))
	return dir
}

func checkConsumer(t *testing.T, dir string, env []string, simRoot, version, message string) {
	t.Helper()
	output := run(t, dir, env, "go", "run", ".")
	if !strings.Contains(output, message) || !strings.Contains(output, filepath.Base(dir)+"-custom-business") {
		t.Fatalf("unexpected consumer output: %s", output)
	}
	for _, name := range []string{"platform", "foundation"} {
		selected := strings.TrimSpace(run(t, dir, env, "go", "list", "-m", "-f", "{{.Version}}", simRoot+"/"+name))
		if selected != version {
			t.Fatalf("%s selected %s, want %s", name, selected, version)
		}
	}
}

func writeModule(t *testing.T, proxy, source, modulePath, version, simRoot string, upgraded bool) {
	t.Helper()
	dir := filepath.Join(proxy, filepath.FromSlash(modulePath), "@v")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	var mod []byte
	var archive bytes.Buffer
	zw := zip.NewWriter(&archive)
	changed := false
	permissionChanged := false
	migrationChanged := false
	err := filepath.WalkDir(source, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unexpected non-regular module file %s", path)
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.HasSuffix(rel, ".go") || rel == "go.mod" {
			data = bytes.ReplaceAll(data, []byte(originalRoot), []byte(simRoot))
		}
		if rel == "go.mod" && strings.HasSuffix(modulePath, "/platform") {
			requirement := regexp.MustCompile(regexp.QuoteMeta(simRoot+"/foundation") + ` [^\s]+`)
			if !requirement.Match(data) {
				return fmt.Errorf("platform foundation requirement not found")
			}
			data = requirement.ReplaceAll(data, []byte(simRoot+"/foundation "+version))
			data = bytes.ReplaceAll(data, []byte("replace "+simRoot+"/foundation => ../foundation\n"), nil)
		}
		if upgraded && filepath.ToSlash(rel) == "identity/internal/application/bootstrap.go" {
			if !bytes.Contains(data, []byte(oldMessage)) {
				return fmt.Errorf("synthetic upgrade marker not found")
			}
			data = bytes.Replace(data, []byte(oldMessage), []byte(newMessage), 1)
			changed = true
		}
		if filepath.ToSlash(rel) == "authorization/roles.go" {
			old := []byte(`{Code: "role.read"},`)
			replacement := []byte(`{Code: "role.read"}, {Code: "role.old"},`)
			if upgraded {
				replacement = []byte(`{Code: "role.read"}, {Code: "role.preview", Requires: []domain.PermissionCode{"role.read"}}, {Code: "role.audit"}, {Code: "role.old", Requires: []domain.PermissionCode{"role.audit"}},`)
			}
			if !bytes.Contains(data, old) {
				return fmt.Errorf("synthetic permission insertion point not found")
			}
			data = bytes.Replace(data, old, replacement, 1)
			permissionChanged = true
		}
		if upgraded && filepath.ToSlash(rel) == "authorization/internal/infrastructure/postgres/store.go" {
			oldEmbed := []byte("var resourceTransactionsMigration string")
			newEmbed := []byte("var resourceTransactionsMigration string\n\n//go:embed 004_simulated_preview.sql\nvar simulatedPreviewMigration string")
			oldList := []byte("{Version: 3, SQL: resourceTransactionsMigration}})")
			newList := []byte("{Version: 3, SQL: resourceTransactionsMigration}, {Version: 4, SQL: simulatedPreviewMigration}})")
			if !bytes.Contains(data, oldEmbed) || !bytes.Contains(data, oldList) {
				return fmt.Errorf("synthetic migration insertion point not found")
			}
			data = bytes.Replace(data, oldEmbed, newEmbed, 1)
			data = bytes.Replace(data, oldList, newList, 1)
			migrationChanged = true
		}
		if rel == "go.mod" {
			mod = append([]byte(nil), data...)
		}
		w, err := zw.Create(modulePath + "@" + version + "/" + filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if upgraded {
		if _, err := os.Stat(filepath.Join(source, "authorization/internal/infrastructure/postgres/004_simulated_preview.sql")); !os.IsNotExist(err) {
			t.Fatal("synthetic migration collides with source")
		}
		w, err := zw.Create(modulePath + "@" + version + "/authorization/internal/infrastructure/postgres/004_simulated_preview.sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(`ALTER TABLE "authorization".roles ADD COLUMN preview_hint text NOT NULL DEFAULT 'simulated';`)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if mod == nil || (upgraded && (!changed || !permissionChanged || !migrationChanged)) {
		t.Fatal("incomplete simulated module snapshot")
	}
	writeBytes(t, filepath.Join(dir, version+".mod"), mod)
	write(t, filepath.Join(dir, version+".info"), fmt.Sprintf(`{"Version":%q,"Time":"2025-01-01T00:00:00Z"}`, version))
	writeBytes(t, filepath.Join(dir, version+".zip"), archive.Bytes())
	write(t, filepath.Join(dir, "list"), "v1.0.0\nv1.1.0\n")
}

func write(t *testing.T, path, value string) { t.Helper(); writeBytes(t, path, []byte(value)) }
func writeBytes(t *testing.T, path string, value []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, value, 0644); err != nil {
		t.Fatal(err)
	}
}
func read(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
func run(t *testing.T, dir string, env []string, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return string(out)
}
