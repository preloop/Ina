package agentcfg

import (
	"slices"
	"testing"
)

func TestReadCodexRoute(t *testing.T) {
	body := `model_provider = 'gateway'
model = "synthetic"
[mcp_servers.files]
command = "x"
[mcp_servers.remote.http_headers]
Authorization = "synthetic"
[model_providers.other]
base_url = "https://other.example.test"
[model_providers.gateway]
base_url = "https://gateway.example.test/v1" # comment
[projects."/work/a[b]"]
trust_level = "trusted"
[hooks.state."/home/x.json:stop:0:0"]
trusted_hash = "x"
`
	route, err := ReadCodexRoute("", body)
	if err != nil || route.BaseURL != "https://gateway.example.test/v1" || route.Provider != "gateway" || !slices.Equal(route.Servers, []string{"files", "remote"}) {
		t.Fatalf("route = %+v, %v", route, err)
	}
	for name, test := range map[string]struct {
		bodies []string
		want   string
	}{
		"default":         {[]string{`model = "x"`}, ""},
		"user wins":       {[]string{`openai_base_url = "https://a.example.test"`, `openai_base_url = "https://b.example.test"`}, "https://b.example.test"},
		"dotted key":      {[]string{"model_provider = \"g\"\nmodel_providers.g.base_url = \"https://g.example.test\""}, "https://g.example.test"},
		"arrays":          {[]string{"notify = [\n  [\"a]\", 'b'], # [\n  [\"c\"],\n]\nmodel_provider = \"g\"\n[[skills.config]]\npath = \"x\"\n[model_providers.g]\nhttp_headers = { \"a=b\" = \"c\" }\nbase_url = \"https://g.example.test\""}, "https://g.example.test"},
		"equals in a key": {[]string{"\"/a=b\" = 1\nopenai_base_url = \"https://a.example.test\""}, "https://a.example.test"},
		"unused provider": {[]string{"[model_providers.g]\nbase_url = \"https://g.example.test\""}, ""},
	} {
		if route, err := ReadCodexRoute(test.bodies...); err != nil || route.BaseURL != test.want {
			t.Errorf("%s: %+v, %v", name, route, err)
		}
	}
	// A wrong destination in a consent question is worse than a refusal.
	for name, body := range map[string]string{
		"profile":         `profile = "work"`,
		"inline provider": `model_providers = { g = { base_url = "https://g.example.test" } }`,
		"inline server":   `mcp_servers.x = { command = "x" }` + "\n" + `mcp_servers = {}`,
		"long string":     "x = \"\"\"\nmodel_provider = \"fake\"\n\"\"\"",
		"bad value":       `model_provider = gateway`,
		"byte order mark": "\ufeffmodel_provider = \"g\"",
		"open array":      "x = [\n\"a\",\nmodel_provider = \"g\"",
		"no value":        "model_provider",
		"open quote":      "x = \"a\nmodel_provider = \"g\"",
		"broken header":   "[model_providers.g\nbase_url = \"https://g.example.test\"",
		"account address": `chatgpt_base_url = "https://g.example.test"`,
		"odd server":      `[mcp_servers."a b"]`,
	} {
		if route, err := ReadCodexRoute(body); err == nil {
			t.Errorf("%s accepted: %+v", name, route)
		}
	}
}
