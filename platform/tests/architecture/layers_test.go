package architecture_test

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const platformPrefix = "github.com/nexxus-io/keel/platform/"

func allowed(contextName, layer, imported string) bool {
	if (layer == "domain" || layer == "application" || layer == "interfaces") && (imported == "database/sql" || strings.HasPrefix(imported, "database/sql/")) {
		return false
	}
	if (layer == "domain" || layer == "application") && (imported == "net/http" || strings.HasPrefix(imported, "net/http/")) {
		return false
	}
	if !strings.Contains(strings.Split(imported, "/")[0], ".") {
		return true
	}
	if strings.HasPrefix(imported, platformPrefix) {
		// Shared lock allocations contain only infrastructure constants; they are
		// not a route into another context's implementation or domain.
		if imported == platformPrefix+"internal/pglocks" {
			return layer == "infrastructure"
		}
		own := platformPrefix + contextName + "/internal/"
		if !strings.HasPrefix(imported, own) {
			return false
		}
		target := strings.Split(strings.TrimPrefix(imported, own), "/")[0]
		switch layer {
		case "domain":
			return target == "domain"
		case "application":
			return target == "application" || target == "domain"
		case "interfaces":
			return target == "interfaces" || target == "application"
		case "infrastructure":
			return target == "infrastructure" || target == "application" || target == "domain"
		}
		return false
	}
	switch layer {
	case "domain", "application":
		return false
	case "interfaces":
		return imported == "github.com/nexxus-io/keel/foundation/module" || imported == "github.com/nexxus-io/keel/foundation/httpjson" || imported == "github.com/gin-gonic/gin" || strings.HasPrefix(imported, "google.golang.org/grpc") || strings.HasPrefix(imported, "google.golang.org/protobuf/")
	case "infrastructure":
		return true
	}
	return false
}

func TestAllPlatformContextLayers(t *testing.T) {
	root := filepath.Join("..", "..")
	contexts, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, ctx := range contexts {
		if !ctx.IsDir() || ctx.Name() == "internal" || ctx.Name() == "tests" || strings.HasPrefix(ctx.Name(), ".") {
			continue
		}
		contextName := ctx.Name()
		private := filepath.Join(root, contextName, "internal")
		if _, err := os.Stat(private); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(private, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			rel, err := filepath.Rel(private, path)
			if err != nil {
				return err
			}
			parts := strings.Split(filepath.ToSlash(rel), "/")
			if len(parts) < 2 {
				return fmt.Errorf("%s: source must be inside a layer", path)
			}
			layer := parts[0]
			if layer != "domain" && layer != "application" && layer != "interfaces" && layer != "infrastructure" {
				return fmt.Errorf("%s: unknown layer %q", path, layer)
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, spec := range file.Imports {
				name, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					return err
				}
				if !allowed(contextName, layer, name) {
					t.Errorf("%s: %s cannot import %s", path, layer, name)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestPlatformLayerRules(t *testing.T) {
	for _, tc := range []struct {
		context, layer, dependency string
		want                       bool
	}{
		{"authorization", "domain", "context", true},
		{"authorization", "domain", "github.com/gin-gonic/gin", false},
		{"authorization", "domain", platformPrefix + "identity/internal/domain", false},
		{"authorization", "application", platformPrefix + "authorization/internal/domain", true},
		{"authorization", "application", "github.com/jackc/pgx/v5", false},
		{"authorization", "interfaces", "database/sql", false},
		{"accountadmin", "interfaces", "github.com/nexxus-io/keel/foundation/httpjson", true},
		{"accountadmin", "application", "github.com/nexxus-io/keel/foundation/httpjson", false},
		{"authorization", "infrastructure", platformPrefix + "authorization/internal/domain", true},
		{"authorization", "infrastructure", platformPrefix + "internal/pglocks", true},
		{"authorization", "domain", platformPrefix + "internal/pglocks", false},
		{"authorization", "application", platformPrefix + "internal/pglocks", false},
	} {
		if got := allowed(tc.context, tc.layer, tc.dependency); got != tc.want {
			t.Errorf("%s/%s -> %s got %v", tc.context, tc.layer, tc.dependency, got)
		}
	}
}
