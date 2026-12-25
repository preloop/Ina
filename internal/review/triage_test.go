package review

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPrivateManifestLocations(t *testing.T) {
	root := repo(t)
	put(t, root, "package.json", "{}")
	put(t, root, "web/package.json", "{}")
	put(t, root, "web/yarn.lock", "present")
	put(t, root, ".github/dependabot.yml", "updates:\n  - package-ecosystem: npm\n    directory: /\n    schedule:\n      interval: weekly")
	put(t, root, "lib/go.mod", "module demo")
	put(t, root, "tools/<demo>&/requirements.txt", "sample>=1")
	put(t, root, "pinned/requirements.txt", "sample==1")
	put(t, root, "ghp_synthetic/package.json", "{}")
	put(t, root, "unsafe\nname/package.json", "{}")
	if err := os.Symlink("web", filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	r := assess(t, root)
	for id, want := range map[string][]string{
		"npm-updates": {"web/package.json"},
		"npm-locks":   {"package.json"},
		"pip-locks":   {"tools/<demo>&/requirements.txt"},
		"gomod-locks": nil, "gomod-updates": nil,
	} {
		if loc := r.Private[id]; !slices.Equal(loc.Paths, want) || len(want) > 0 && loc.Reason == "" {
			t.Errorf("%s: %+v", id, loc)
		}
	}
	page, err := HTML(r)
	if err != nil || !strings.Contains(string(page), "tools/&lt;demo&gt;&amp;/requirements.txt") {
		t.Fatal("missing escaped path", err)
	}
	for _, bad := range []string{"sample>=", "sample&gt;", "ghp_synthetic", "unsafe\nname", "alias/package.json"} {
		if strings.Contains(string(page), bad) {
			t.Error("unsafe locator", bad)
		}
	}
	data, err := json.Marshal(r)
	if err != nil || strings.Contains(string(data), "package.json") || strings.Contains(string(data), "requirements.txt") {
		t.Fatal("private JSON", err)
	}
}

func TestLocationLimitAndUncertainty(t *testing.T) {
	root := repo(t)
	for i := maxLocations + 2; i > 0; i-- {
		put(t, root, fmt.Sprintf("dir%02d/package.json", i), "{}")
	}
	r := assess(t, root)
	for _, id := range []string{"npm-locks", "npm-updates"} {
		loc := r.Private[id]
		if loc.Total != maxLocations+2 || len(loc.Paths) != maxLocations || !slices.IsSorted(loc.Paths) || loc.Paths[0] != "dir01/package.json" {
			t.Error(loc)
		}
	}
	if err := os.Symlink("dir01/package.json", filepath.Join(root, "package.json")); err != nil {
		t.Fatal(err)
	}
	r = assess(t, root)
	expect(t, r, "npm-updates", "unknown")
	if len(r.Private) > 0 {
		t.Fatal("reported incomplete coverage")
	}
}

func TestGuideLinks(t *testing.T) {
	root := repo(t)
	put(t, root, "TESTING.md", "[Plan](docs/TEST_COVERAGE_PLAN.md)")
	put(t, root, "docs/SECURITY.md", "[Response](./policy.md#reply)")
	put(t, root, "docs/policy.md", "policy")
	put(t, root, "docs/archive/TESTING.md", "[Old](missing.md)")
	put(t, root, "README.md", "[Other](missing.md)")
	r := assess(t, root)
	evidence := expect(t, r, "guide-links", "gap")
	if !strings.Contains(evidence, "Checked 2") || !slices.Equal(r.Private["guide-links"].Paths, []string{"TESTING.md → docs/TEST_COVERAGE_PLAN.md"}) {
		t.Fatal(evidence, r.Private)
	}
	put(t, root, "docs/TEST_COVERAGE_PLAN.md", "plan")
	r = assess(t, root)
	expect(t, r, "guide-links", "pass")
	if len(r.Private) != 0 {
		t.Fatal("stale locations")
	}
}

func TestUnsupportedGuideLinks(t *testing.T) {
	root := repo(t)
	put(t, root, "docs/plan.md", "plan")
	put(t, root, "nested/.git/HEAD", "sample")
	if err := os.Symlink("docs", filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("docs/plan.md", filepath.Join(root, "link.md")); err != nil {
		t.Fatal(err)
	}
	put(t, root, ".github/SECURITY.md", "[External](https://example.invalid/x.md)")
	put(t, root, "TESTING.md", strings.Join([]string{
		"[anchor](#section) [route](/help/a.md) [site](//host/path.md) [generated](guides/start/)",
		"[outside](../x.md) [encoded](%2e%2e/x.md) [archive](docs/archive/x.md)",
		"![image](missing.md) [dynamic](docs/{name}.md) [ref][id]",
		"`[inline](x.md)`", "    [indent](x.md)", "<!--", "[comment](x.md)", "-->",
		"````md", "[example](x.md)", "```", "[inside](x.md)", "````",
		"~~~", "[sample](x.md)", "~~~",
		"[case](docs/PLAN.md) [link](link.md) [alias](alias/x.md) [nested](nested/x.md)",
	}, "\n"))
	r := assess(t, root)
	expect(t, r, "guide-links", "unknown")
	if len(r.Private) != 0 {
		t.Fatal("unsupported link reported")
	}
}

func TestIncompleteGuideInventory(t *testing.T) {
	root := repo(t)
	put(t, root, "TESTING.md", "[Plan](plan.md)")
	put(t, root, "plan.md", "present")
	if err := os.Symlink("elsewhere", filepath.Join(root, "docs")); err != nil {
		t.Fatal(err)
	}
	expect(t, assess(t, root), "guide-links", "unknown")

	p := &project{partial: true, files: map[string]string{"TESTING.md": "[Plan](plan.md)"}}
	var r Record
	p.guideLinks(&r)
	if strings.Contains(expect(t, r, "guide-links", "unknown"), "Missing targets") || len(r.Private) != 0 {
		t.Fatal("incomplete walk cannot establish a missing target")
	}
}
