package agentcfg

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Decode exact keys with duplicate detection. Unknown fields never reach
// inventory records. Malformed input never contributes positive evidence.
type object = map[string]any

func decode(d *json.Decoder, depth int) (any, bool) {
	if depth > 32 {
		return nil, false
	}
	t, err := d.Token()
	if err != nil {
		return nil, false
	}
	switch t {
	case json.Delim('{'):
		obj := object{}
		for d.More() {
			k, err := d.Token()
			key, ok := k.(string)
			if err != nil || !ok {
				return nil, false
			}
			if _, dup := obj[key]; dup {
				return nil, false
			}
			val, ok := decode(d, depth+1)
			if !ok {
				return nil, false
			}
			obj[key] = val
		}
		end, err := d.Token()
		return obj, err == nil && end == json.Delim('}')
	case json.Delim('['):
		var arr []any
		for d.More() {
			val, ok := decode(d, depth+1)
			if !ok {
				return nil, false
			}
			arr = append(arr, val)
		}
		end, err := d.Token()
		return arr, err == nil && end == json.Delim(']')
	}
	return t, true
}

func (f *File) settings(body []byte, claude bool) {
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	val, ok := decode(d, 0)
	cfg, valid := val.(object)
	if !ok || !valid || d.Decode(new(any)) != io.EOF {
		f.Incomplete = true
		return
	}
	if claude {
		f.claude(cfg)
	}
	found := false
	for _, key := range []string{"mcpServers", "servers"} {
		if _, present := cfg[key]; !present {
			continue
		}
		found = true
		servers, ok := cfg[key].(object)
		if !ok || len(servers) > 128 {
			f.Incomplete = true
			continue
		}
		var names []string
		for name := range servers {
			names = append(names, name)
		}
		slices.Sort(names)
		f.Settings = append(f.Settings, fmt.Sprintf("%s %d", key, len(names)))
		for i, name := range names {
			server, ok := servers[name].(object)
			if !ok {
				f.Incomplete = true
				continue
			}
			f.server(fmt.Sprintf("%s #%d", key, i+1), server)
		}
	}
	if !claude && !found {
		f.Incomplete = true
	}
}

var variable = regexp.MustCompile(`^(?:\$[A-Za-z_][A-Za-z0-9_]*|\$\{(?:(?:env|input):)?[A-Za-z_][A-Za-z0-9_.-]*\}|\{env:[A-Za-z_][A-Za-z0-9_]*\})$`)

func (f *File) credential(field string, value any, ref bool) {
	s, ok := value.(string)
	if !ok {
		f.Incomplete = true
		return
	}
	if s == "" {
		return
	}
	if len(f.Credentials) >= 256 {
		f.Incomplete = true
		return
	}
	storage := "inline"
	if ref || variable.MatchString(strings.TrimPrefix(s, "Bearer ")) {
		storage = "referenced"
	}
	f.Credentials = append(f.Credentials, Credential{field, storage})
}

func (f *File) secrets(label string, cfg object) {
	for _, name := range []string{"apiKey", "api_key", "token", "password", "secret", "client_secret", "access_token", "bearer_token", "authorization", "bearer_token_env_var", "env_key"} {
		if v, ok := cfg[name]; ok {
			f.credential(label+"."+name, v, name == "bearer_token_env_var" || name == "env_key")
		}
	}
	for _, key := range []string{"headers", "http_headers", "env_http_headers", "env"} {
		v, ok := cfg[key]
		if !ok {
			continue
		}
		fields, ok := v.(object)
		if !ok || len(fields) > 256 {
			f.Incomplete = true
			continue
		}
		var keys []string
		for name := range fields {
			keys = append(keys, name)
		}
		slices.Sort(keys)
		for i, name := range keys {
			if label == "settings" && key == "env" && isGatewayKey(name) {
				continue
			}
			f.credential(fmt.Sprintf("%s.%s #%d", label, key, i+1), fields[name], key == "env_http_headers")
		}
	}
}

func isGatewayKey(name string) bool {
	return name == "ANTHROPIC_BASE_URL" || name == "OPENAI_BASE_URL" || name == "OPENAI_API_BASE"
}

func (f *File) endpoint(label string, raw any, mcp bool) bool {
	s, ok := raw.(string)
	u, err := url.Parse(s)
	if !ok || err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
		f.Incomplete = true
		return false
	}
	if u.User != nil {
		f.credential(label+".userinfo", u.User.Username(), false)
		if password, ok := u.User.Password(); ok {
			f.credential(label+".password", password, false)
		}
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		f.Incomplete = true
	}
	for _, name := range slices.Sorted(maps.Keys(query)) {
		for _, v := range query[name] {
			f.credential(label+".query", v, false)
		}
	}
	if mcp {
		f.signal("AIG-07", u.Scheme == "https", label+" "+u.Scheme)
	}
	return true
}

var secretArg = regexp.MustCompile(`(?i)^(?:--?)(?:api[-_]?key|token|password|secret|access[-_]?token|bearer[-_]?token|header|H)(?:=(.*))?$`)

func (f *File) server(label string, cfg object) {
	f.secrets(label, cfg)
	if raw, ok := cfg["url"]; ok {
		f.endpoint(label+".url", raw, true)
	} else if cmd, ok := cfg["command"].(string); ok && cmd != "" {
		f.Settings = append(f.Settings, label+" stdio")
	} else {
		f.Incomplete = true
	}
	if args, present := cfg["args"]; present {
		list, ok := args.([]any)
		if !ok {
			f.Incomplete = true
			return
		}
		for i, v := range list {
			arg, ok := v.(string)
			if !ok {
				f.Incomplete = true
				continue
			}
			match := secretArg.FindStringSubmatch(arg)
			if match == nil {
				continue
			}
			value := match[1]
			if value == "" && i+1 < len(list) {
				value, _ = list[i+1].(string)
			}
			if strings.HasPrefix(strings.ToLower(value), "authorization:") {
				value = strings.TrimSpace(value[len("authorization:"):])
			}
			if value == "" {
				f.Incomplete = true
				continue
			}
			f.credential(fmt.Sprintf("%s.args #%d", label, i+1), value, false)
		}
	}
	if auto, ok := cfg["autoApprove"]; ok {
		switch a := auto.(type) {
		case bool:
			f.signal("AIG-06", !a, label+" autoApprove")
		case []any:
			broad := false
			for _, tool := range a {
				if tool == "*" {
					broad = true
				}
			}
			f.signal("AIG-06", !broad, label+" autoApprove")
		default:
			f.Incomplete = true
		}
	}
}

var broadTool = regexp.MustCompile(`(?i)^(?:\*|(?:bash|powershell|shell|execute|write|edit|read|webfetch)(?:\(\s*\*?\s*\))?|[^()]+\(\s*\*\s*\)|mcp__[^()]+__\*)$`)

func (f *File) claude(cfg object) {
	f.secrets("settings", cfg)
	permissions, ok := cfg["permissions"].(object)
	if _, present := cfg["permissions"]; present && !ok {
		f.Incomplete = true
	}
	for _, k := range []string{"deny", "ask"} {
		if v, present := permissions[k]; present {
			rules, ok := v.([]any)
			if !ok {
				f.Incomplete = true
				continue
			}
			f.Settings = append(f.Settings, fmt.Sprintf("permissions.%s (%d)", k, len(rules)))
		}
	}
	if permissions["disableBypassPermissionsMode"] == "disable" {
		f.Settings = append(f.Settings, "disableBypassPermissionsMode enabled")
	}
	if raw, present := permissions["allow"]; present {
		allow, ok := raw.([]any)
		if !ok {
			f.Incomplete = true
		}
		broad := false
		for _, v := range allow {
			s, ok := v.(string)
			if !ok || s == "" {
				f.Incomplete = true
				continue
			}
			broad = broad || broadTool.MatchString(strings.TrimSpace(s))
		}
		f.signal("AIG-06", !broad, fmt.Sprintf("permissions.allow (%d)", len(allow)))
	}
	if mode, present := permissions["defaultMode"]; present {
		switch mode {
		case "default", "plan", "acceptEdits", "dontAsk", "bypassPermissions", "auto":
			f.signal("AIG-10", mode == "default" || mode == "plan", "defaultMode "+mode.(string))
			if mode == "bypassPermissions" {
				f.signal("AIG-06", false, "bypassPermissions")
			}
		default:
			f.Incomplete = true
		}
	}
	for _, obj := range []object{cfg, permissions} {
		for _, flag := range []string{"dangerouslySkipPermissions", "bypassPermissions", "allowAllTools"} {
			if value, exists := obj[flag]; exists {
				bypass, ok := value.(bool)
				if !ok {
					f.Incomplete = true
					continue
				}
				f.signal("AIG-06", !bypass, flag)
				if bypass {
					f.signal("AIG-10", false, flag)
				}
			}
		}
	}
	hooks := false
	if raw, exists := cfg["hooks"]; exists {
		events, ok := raw.(object)
		if !ok {
			f.Incomplete = true
		}
		for _, event := range []string{"PreToolUse", "PostToolUse", "PermissionRequest", "PostToolUseFailure", "UserPromptSubmit", "Stop", "SessionStart"} {
			groups, _ := events[event].([]any)
			for _, entry := range groups {
				group, _ := entry.(object)
				handlers, _ := group["hooks"].([]any)
				for _, item := range handlers {
					handler, _ := item.(object)
					key := map[string]string{"command": "command", "http": "url", "prompt": "prompt", "agent": "prompt"}
					kind, _ := handler["type"].(string)
					v, _ := handler[key[kind]].(string)
					if kind == "http" {
						f.secrets("hook", handler)
						if f.endpoint("hook.url", v, false) {
							hooks = true
						}
					} else if key[kind] != "" && strings.TrimSpace(v) != "" {
						hooks = true
					}
				}
			}
		}
	}
	if cfg["disableAllHooks"] == true {
		hooks = false
	}
	gateway := false
	env, _ := cfg["env"].(object)
	for _, name := range []string{"ANTHROPIC_BASE_URL", "OPENAI_BASE_URL", "OPENAI_API_BASE"} {
		if v, ok := env[name]; ok && f.endpoint("env."+name, v, false) {
			gateway = true
		}
	}
	if len(permissions) > 0 || cfg["hooks"] != nil || cfg["env"] != nil || cfg["disableAllHooks"] != nil {
		f.signal("AIG-09", hooks || gateway, fmt.Sprintf("hooks %t / gateway base URL %t", hooks, gateway))
	}
}
