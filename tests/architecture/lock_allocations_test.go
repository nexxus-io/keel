package architecture_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// This checks the platform lock registry and bootstrap implementation. It cannot find
// unregistered lock IDs hidden in arbitrary SQL or consumer projects.
func TestPlatformLockAllocationsAndBootstrap(t *testing.T) {
	root := filepath.Join("..", "..")
	used := map[int64]string{}
	var bootstrap string
	readConstants := func(path string, all bool) error {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		for _, declaration := range file.Decls {
			gen, ok := declaration.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, raw := range gen.Specs {
				spec := raw.(*ast.ValueSpec)
				if len(spec.Names) != 1 || (!all && !strings.HasSuffix(spec.Names[0].Name, "LockID")) {
					continue
				}
				if len(spec.Values) != 1 {
					return fmt.Errorf("%s: %s must explicitly define its lock ID", path, spec.Names[0].Name)
				}
				literal, ok := spec.Values[0].(*ast.BasicLit)
				if !ok || literal.Kind != token.INT {
					return fmt.Errorf("%s: %s must use an integer literal", path, spec.Names[0].Name)
				}
				id, err := strconv.ParseInt(literal.Value, 0, 64)
				if err != nil || id == 0 {
					return fmt.Errorf("%s: invalid lock ID", path)
				}
				name := path + ":" + spec.Names[0].Name
				if previous, exists := used[id]; exists {
					return fmt.Errorf("lock ID %d reused by %s and %s", id, previous, name)
				}
				used[id] = name
				if all && spec.Names[0].Name == "IdentityBootstrap" {
					bootstrap = literal.Value
				}
			}
		}
		return nil
	}
	if err := readConstants(filepath.Join(root, "platform/internal/pglocks/locks.go"), true); err != nil {
		t.Fatal(err)
	}
	if bootstrap == "" {
		t.Fatal("identity bootstrap allocation is missing")
	}
	script, err := os.ReadFile(filepath.Join(root, "platform/identity/internal/infrastructure/postgres/store.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(script), "pg_advisory_xact_lock($1)`, pglocks.IdentityBootstrap") {
		t.Fatal("admin bootstrap must use the registered identity bootstrap lock")
	}
}
