package agentcfg

import (
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Narrow TOML subset. Never search arbitrary text for apparent assignments.
// Unsupported multi-line values and ambiguous keys make the snapshot incomplete.
var (
	tableName = regexp.MustCompile(`^\[([a-zA-Z0-9_-]+)(?:\.("[^"\\]+"|'[^']+'|[a-zA-Z0-9_-]+))?(?:\.([a-z_]+))?\]\s*(?:#.*)?$`)
	keyName   = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	quoted    = regexp.MustCompile(`^(?:"(?:[^"\\]|\\.)*"|'[^']*')`)
)

func stringValue(v string) (string, string, bool) {
	s := quoted.FindString(v)
	if s == "" {
		return "", "", false
	}
	tail := strings.TrimSpace(v[len(s):])
	if s[0] == '\'' {
		return s[1 : len(s)-1], tail, true
	}
	value, err := strconv.Unquote(s)
	return value, tail, err == nil
}

func scalar(v string) (any, bool) {
	if s, rest, ok := stringValue(v); ok {
		return s, rest == "" || strings.HasPrefix(rest, "#")
	}
	if strings.HasPrefix(v, "[") || strings.HasPrefix(v, "{") {
		inline := v[0] == '{'
		var arr []any
		fields := object{}
		v = strings.TrimSpace(v[1:])
		for len(v) > 0 && v[0] != ']' && v[0] != '}' {
			var key string
			if inline {
				key, v, _ = strings.Cut(v, "=")
				key = strings.TrimSpace(key)
				if _, dup := fields[key]; dup || !keyName.MatchString(key) {
					return nil, false
				}
				v = strings.TrimSpace(v)
			}
			s, rest, ok := stringValue(v)
			if !ok {
				return nil, false
			}
			if inline {
				fields[key] = s
			} else {
				arr = append(arr, s)
			}
			v = rest
			if !strings.HasPrefix(v, ",") {
				break
			}
			v = strings.TrimSpace(v[1:])
		}
		if len(v) == 0 {
			return nil, false
		}
		tail := strings.TrimSpace(v[1:])
		if tail != "" && !strings.HasPrefix(tail, "#") {
			return nil, false
		}
		if inline {
			return fields, v[0] == '}'
		}
		return arr, v[0] == ']'
	}
	v, _, _ = strings.Cut(v, "#")
	v = strings.TrimSpace(v)
	if v == "true" || v == "false" {
		return v == "true", true
	}
	_, err := strconv.Atoi(v)
	return nil, err == nil
}

func (f *File) codex(root *os.Root, body string) {
	servers := map[string]object{}
	seen := map[string]bool{}
	section, name, sub := "", "", ""
	gateway := false
	for raw := range strings.Lines(body) {
		line := strings.TrimSpace(raw)
		if line == "" || line[0] == '#' {
			continue
		}
		if line[0] == '[' {
			m := tableName.FindStringSubmatch(line)
			if m == nil {
				f.Incomplete = true
				return
			}
			section, name, sub = m[1], strings.Trim(m[2], "'\""), m[3]
			if section == "mcp_servers" {
				if name == "" || len(servers) >= 128 {
					f.Incomplete = true
					return
				}
				if servers[name] == nil {
					servers[name] = object{}
				}
			}
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		id := strings.Join([]string{section, name, sub, k}, "/")
		if !ok || !keyName.MatchString(k) || seen[id] {
			f.Incomplete = true
			return
		}
		seen[id] = true
		val, ok := scalar(strings.TrimSpace(v))
		if !ok {
			f.Incomplete = true
			return
		}
		if section == "mcp_servers" {
			server := servers[name]
			if sub == "" {
				server[k] = val
				continue
			}
			if server[sub] == nil {
				server[sub] = object{}
			}
			fields, ok := server[sub].(object)
			if !ok || fields[k] != nil {
				f.Incomplete = true
				return
			}
			fields[k] = val
			continue
		}
		if section == "sandbox_workspace_write" && k == "network_access" {
			if enabled, ok := val.(bool); ok {
				f.Settings = append(f.Settings, fmt.Sprintf("workspace network_access %t", enabled))
			} else {
				f.Incomplete = true
			}
		}
		if section != "" && section != "profiles" && section != "model_providers" {
			continue
		}
		switch k {
		case "approval_policy":
			switch val {
			case "never", "on-request", "on-failure", "untrusted":
				f.signal("AIG-10", val != "never", "approval_policy "+val.(string))
			default:
				f.Incomplete = true
			}
		case "sandbox_mode":
			switch val {
			case "read-only", "workspace-write", "danger-full-access":
				f.signal("AIG-13", val != "danger-full-access", "sandbox_mode "+val.(string))
				if val == "danger-full-access" {
					f.signal("AIG-06", false, "sandbox unrestricted")
				}
			default:
				f.Incomplete = true
			}
		case "dangerously_bypass_approvals_and_sandbox":
			if flag, ok := val.(bool); ok && flag {
				for _, id := range []string{"AIG-06", "AIG-10", "AIG-13"} {
					f.signal(id, false, "bypass enabled")
				}
			}
		case "base_url", "openai_base_url":
			if f.endpoint(k, val, false) {
				gateway = true
			}
		case "model_instructions_file", "experimental_instructions_file":
			target, _ := val.(string)
			f.checkTarget(root, ".", target)
		case "env_key", "api_key", "experimental_bearer_token":
			f.credential(k, val, k == "env_key")
		case "http_headers", "env_http_headers":
			f.secrets("provider", object{k: val})
		}
	}
	f.signal("AIG-09", gateway, fmt.Sprintf("gateway base URL %t", gateway))
	for i, name := range slices.Sorted(maps.Keys(servers)) {
		f.server(fmt.Sprintf("mcp_servers #%d", i+1), servers[name])
	}
}
