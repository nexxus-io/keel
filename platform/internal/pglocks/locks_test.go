package pglocks

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"testing"
)

// Parse the allocations rather than repeating a hand-maintained list: adding a
// constant automatically brings it under the uniqueness check.
func validateAllocations(source any) error {
	file, err := parser.ParseFile(token.NewFileSet(), "locks.go", source, 0)
	if err != nil {
		return err
	}
	used := map[int64]string{}
	for _, declaration := range file.Decls {
		gen, ok := declaration.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, raw := range gen.Specs {
			spec := raw.(*ast.ValueSpec)
			if len(spec.Names) != 1 || len(spec.Values) != 1 {
				return fmt.Errorf("each lock allocation needs one explicit integer literal")
			}
			literal, ok := spec.Values[0].(*ast.BasicLit)
			if !ok || literal.Kind != token.INT {
				return fmt.Errorf("%s must use an explicit integer literal", spec.Names[0].Name)
			}
			id, err := strconv.ParseInt(literal.Value, 0, 64)
			if err != nil || id == 0 {
				return fmt.Errorf("invalid lock ID for %s", spec.Names[0].Name)
			}
			if other, exists := used[id]; exists {
				return fmt.Errorf("%s and %s use the same advisory lock ID %d", other, spec.Names[0].Name, id)
			}
			used[id] = spec.Names[0].Name
		}
	}
	if len(used) == 0 {
		return fmt.Errorf("no lock allocations found")
	}
	return nil
}

func TestAllocationsAreDistinct(t *testing.T) {
	source, err := os.ReadFile("locks.go")
	if err != nil {
		t.Fatal(err)
	}
	if err := validateAllocations(source); err != nil {
		t.Fatal(err)
	}
}

func TestAllocationRuleExamples(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		valid        bool
	}{
		{"different", "package p; const ( A int64 = 1; B int64 = 2 )", true},
		{"duplicate", "package p; const ( A int64 = 1; B int64 = 1 )", false},
		{"zero", "package p; const A int64 = 0", false},
		{"implicit", "package p; const ( A int64 = 1; B )", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateAllocations(tc.source); (err == nil) != tc.valid {
				t.Fatalf("valid=%t, got error %v", tc.valid, err)
			}
		})
	}
}
