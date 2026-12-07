package architecture_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The shared host must be usable without system modules or an application root.
func TestFoundationDoesNotDependOnPlatformOrApplication(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "./...")
	cmd.Dir = filepath.Join("..", "..", "foundation")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	for _, dep := range strings.Fields(string(out)) {
		if strings.HasPrefix(dep, "github.com/nexxus-io/keel/platform/") || strings.HasPrefix(dep, "github.com/nexxus-io/keel/internal/") {
			t.Errorf("foundation depends on system or application package %s", dep)
		}
	}
}
