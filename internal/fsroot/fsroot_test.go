package fsroot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheck(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Check(dir); err != nil {
		t.Errorf("existing directory: %v", err)
	}
	for name, p := range map[string]string{"missing": filepath.Join(dir, "missing"), "regular file": file} {
		err := Check(p)
		if err == nil {
			t.Errorf("%s: no error", name)
		} else if strings.Contains(err.Error(), dir) {
			t.Errorf("%s: error holds the path: %v", name, err)
		}
	}
}
