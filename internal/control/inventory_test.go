package control

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func fixture(test *testing.T, records map[string]string) *os.Root {
	test.Helper()
	root, err := os.OpenRoot(test.TempDir())
	if err != nil {
		test.Fatal(err)
	}
	test.Cleanup(func() { root.Close() })
	for name, data := range records {
		if err := root.MkdirAll(filepath.Dir(name), 0700); err != nil {
			test.Fatal(err)
		}
		if err := root.WriteFile(name, []byte(data), 0600); err != nil {
			test.Fatal(err)
		}
	}
	return root
}

func checkInventory(test *testing.T, root *os.Root, id, status string, complete bool, want ...Evidence) Result {
	test.Helper()
	results, ok := Evaluate(root, []Rule{{id, true, "Review."}}, time.Time{}, nil)
	got := results[0]
	if ok != complete || got.Status != status || !slices.Equal(got.Evidence, want) || (got.Next == "") != (status == "pass") {
		test.Fatalf("complete=%v result=%+v want %v %s %v", ok, got, complete, status, want)
	}
	return got
}

func TestInventoryPaths(test *testing.T) {
	records := map[string]string{
		"other/go.sum": "ignore", "cli/sub/go.sum": "ignore", "backend/SECURITY.md": "ignore",
		".github/workflows/test.yaml": "ignore", ".github/workflows/build.yml": "ignore",
		"frontend/ina-ci.txt": "fail", "docs/ina-ci.txt": "ignore",
	}
	for _, id := range []string{"lock", "policy", "ci"} {
		checkInventory(test, fixture(test, records), id, "unknown", true)
	}
	var locks []Evidence
	for _, dir := range []string{".", "cli", "backend", "frontend"} {
		for _, name := range strings.Fields("go.sum Cargo.lock package-lock.json yarn.lock pnpm-lock.yaml poetry.lock uv.lock") {
			path := filepath.Join(dir, name)
			records[path] = path
			locks = append(locks, Evidence{fmt.Sprintf("lock-%d", len(locks)+1), Digest([]byte(path))})
		}
	}
	checkInventory(test, fixture(test, records), "lock", "pass", true, locks...)
	for index, path := range []string{"cli/go.sum", "backend/go.sum", "frontend/go.sum"} {
		root := fixture(test, map[string]string{path: path})
		checkInventory(test, root, "lock", "pass", true, locks[(index+1)*7])
	}
	for index, path := range []string{"SECURITY.md", ".github/SECURITY.md", "docs/SECURITY.md"} {
		root := fixture(test, map[string]string{path: "policy"})
		checkInventory(test, root, "policy", "pass", true, Evidence{fmt.Sprintf("policy-%d", index+1), Digest([]byte("policy"))})
	}
}

func TestInventoryCI(test *testing.T) {
	const pass = "checks-configured\npass\n"
	const fail = pass + "fail\n"
	declared := Evidence{"ci-2", Digest([]byte(pass))}
	failed := Evidence{"ci-2", Digest([]byte(fail))}
	checkInventory(test, fixture(test, map[string]string{"ina-ci.txt": pass}), "ci", "unknown", true, declared)
	checkInventory(test, fixture(test, map[string]string{"ina-ci.txt": fail}), "ci", "fail", true, failed)
	workflows := map[string]string{
		"ci-1": ".gitlab-ci.yml",
		"ci-3": ".github/workflows/ci.yml",
		"ci-4": ".github/workflows/ci.yaml",
		"ci-5": ".github/workflows/test.yml",
	}
	for id, path := range workflows {
		records := map[string]string{path: "fail\n"}
		config := Evidence{id, Digest([]byte("fail\n"))}
		got := checkInventory(test, fixture(test, records), "ci", "unknown", true, config)
		for _, text := range []string{"ina-ci.txt", "checks-configured", "pass", "fail"} {
			if !strings.Contains(got.Next, text) {
				test.Fatal(got.Next)
			}
		}
		records["ina-ci.txt"] = pass
		want := []Evidence{declared, config}
		if id == "ci-1" {
			slices.Reverse(want)
		}
		checkInventory(test, fixture(test, records), "ci", "pass", true, want...)
	}
	records := map[string]string{".gitlab-ci.yml": "one", ".github/workflows/ci.yml": "two"}
	first, last := Evidence{"ci-1", Digest([]byte("one"))}, Evidence{"ci-3", Digest([]byte("two"))}
	checkInventory(test, fixture(test, records), "ci", "unknown", true, first, last)
	records["ina-ci.txt"] = "pass\n"
	malformed := Evidence{"ci-2", Digest([]byte("pass\n"))}
	checkInventory(test, fixture(test, records), "ci", "unknown", true, first, malformed, last)
	records["ina-ci.txt"] = fail
	checkInventory(test, fixture(test, records), "ci", "fail", true, first, failed, last)
	records["ina-ci.txt"] = pass
	checkInventory(test, fixture(test, records), "ci", "pass", true, first, declared, last)
}

func TestInventoryBoundaries(test *testing.T) {
	for _, link := range []string{".github", ".github/workflows", ".github/workflows/ci.yml"} {
		target := filepath.Join(filepath.Dir(link), "other")
		path := strings.Replace(".github/workflows/ci.yml", link, target, 1)
		root := fixture(test, map[string]string{path: "hidden", "ina-ci.txt": "fail"})
		if err := root.Symlink("other", link); err != nil {
			test.Fatal(err)
		}
		checkInventory(test, root, "ci", "fail", false, Evidence{"ci-2", Digest([]byte("fail"))})
	}
	for _, marker := range []string{".github/.git", ".github/workflows/.git/HEAD"} {
		root := fixture(test, map[string]string{marker: "marker", ".github/workflows/ci.yml": "hidden"})
		checkInventory(test, root, "ci", "unknown", false)
	}
	for _, path := range []string{"backend/.git", "frontend/.git/HEAD", "cli/go.sum"} {
		records := map[string]string{"go.sum": "safe", path: strings.Repeat("x", 1<<20+1)}
		if dir, _, _ := strings.Cut(path, "/"); dir != "cli" {
			records[dir+"/go.sum"] = "hidden"
		}
		checkInventory(test, fixture(test, records), "lock", "unknown", false, Evidence{"lock-1", Digest([]byte("safe"))})
	}
}
