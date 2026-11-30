package hotspotlive

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The point of this service is that it never starts a process (WPSD's dashboard
// spends its time in shell-outs). Fail the build if anything imports os/exec.
func TestNoExec(t *testing.T) {
	checked := 0
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == "testdata") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		checked++
		if strings.Contains(string(b), `"os/exec"`) || strings.Contains(string(b), "syscall.Exec") ||
			strings.Contains(string(b), "ForkExec") || strings.Contains(string(b), "StartProcess") {
			t.Errorf("%s starts processes", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 8 {
		t.Fatalf("checked only %d files; the walk is broken", checked)
	}
}
