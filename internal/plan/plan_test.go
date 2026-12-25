package plan

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiscovery(test *testing.T) {
	parent := test.TempDir()
	for _, name := range []string{"one", "one/nested", "two", "vendor/ignored", ".hidden"} {
		os.MkdirAll(filepath.Join(parent, name, ".git"), 0700)
	}
	os.Symlink(filepath.Join(parent, "one"), filepath.Join(parent, "alias"))
	os.Mkdir(filepath.Join(parent, "sub"), 0700)
	os.WriteFile(filepath.Join(parent, "sub/.git"), nil, 0600)
	roots, err := Roots(nil, parent)
	if err != nil || len(roots) != 3 {
		test.Fatal(err, len(roots))
	}
	if _, err := Outside(filepath.Join(parent, "alias/out"), roots); err == nil {
		test.Fatal("escape")
	}
}
