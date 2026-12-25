package review

import (
	"strings"
	"testing"
)

func TestDependabotDirectories(t *testing.T) {
	root := repo(t)
	put(t, root, "requirements.txt", "a==1")
	put(t, root, "api/pyproject.toml", "[project]")
	put(t, root, "api/requirements.txt", "b==1")
	put(t, root, "api/package.json", "{}")
	put(t, root, ".github/dependabot.yml", `updates:
  - package-ecosystem: "pip"
    directories:
      - '/'
      - "/api/" # both manifests
    ignore:
      - dependency-name: "*"
        versions:
          - "1.*"
    schedule:
      interval: 'weekly'
  - package-ecosystem: npm
    directory: "/"
    schedule:
      interval: daily
`)
	r := assess(t, root)
	if got := expect(t, r, "pip-updates", "pass"); !strings.Contains(got, "3 of 3") {
		t.Error(got)
	}
	expect(t, r, "npm-updates", "gap")
}

func TestDependabotDirectoryScope(t *testing.T) {
	for _, tc := range []struct{ name, fields, status string }{
		{"indentless", `directories:
    - /api
    schedule:
      interval: monthly`, "pass"},
		{"literal alongside pattern", `schedule:
      interval: weekly
    directories:
      - /api
      - "/other/*"`, "pass"},
		{"nested interval", `directories:
      - /api
    schedule:
      day: monday
    groups:
      example:
        interval: weekly`, "gap"},
		{"nested list", `directories:
      - /other
    ignore:
      - dependency-name: "*"
        versions:
          - /api
    schedule:
      interval: weekly`, "gap"},
		{"disabled", `directories:
      - /api
    schedule:
      interval: weekly
    open-pull-requests-limit: "0"`, "gap"},
		{"wrong interval", `directories:
      - /api
    schedule:
      interval: never
    groups:
      example:
        interval: weekly`, "gap"},
		{"separate schedules", `directories:
      - /api
  - package-ecosystem: pip
    directory: /other
    schedule:
      interval: daily`, "gap"},
		{"pattern", `directories:
      - "/other"
      - "/**"
    schedule:
      interval: weekly`, "unknown"},
		{"singular pattern", `directory: "/a*/../api"
    schedule:
      interval: weekly`, "unknown"},
		{"disabled pattern", `directories:
      - "/*"
    schedule:
      interval: weekly
    open-pull-requests-limit: 0`, "gap"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := repo(t)
			put(t, root, "api/requirements.txt", "a==1")
			put(t, root, "api/package.json", "{}")
			put(t, root, ".github/dependabot.yaml",
				"updates:\n  - package-ecosystem: pip\n    "+tc.fields)
			r := assess(t, root)
			expect(t, r, "npm-updates", "gap")
			expect(t, r, "pip-updates", tc.status)
			_, located := r.Private["pip-updates"]
			if located != (tc.status == "gap") {
				t.Errorf("unexpected locations: %v", r.Private)
			}
		})
	}
}
