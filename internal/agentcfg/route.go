package agentcfg

import (
	"errors"
	"slices"
	"strings"
)

// CodexRoute is where a Codex configuration sends prompts and which MCP
// servers it names.
type CodexRoute struct {
	Provider string
	BaseURL  string
	Servers  []string
}

var errRoute = errors.New("the configuration of Codex uses a form Ina cannot read, so the destination is not known")

// keyPath splits a dotted TOML key. Quoted parts may contain dots.
func keyPath(text string) ([]string, bool) {
	var parts []string
	for {
		text = strings.TrimSpace(text)
		if text == "" {
			return nil, false
		}
		if text[0] == '"' || text[0] == '\'' {
			value, rest, ok := stringValue(text)
			if !ok {
				return nil, false
			}
			parts, text = append(parts, value), rest
		} else {
			end := strings.IndexAny(text, ". \t")
			if end < 0 {
				end = len(text)
			}
			if !keyName.MatchString(text[:end]) {
				return nil, false
			}
			parts, text = append(parts, text[:end]), strings.TrimSpace(text[end:])
		}
		if text == "" {
			return parts, true
		}
		if text[0] != '.' {
			return nil, false
		}
		text = text[1:]
	}
}

// ReadCodexRoute reads only the keys that decide the destination. Later
// bodies win. It fails when a form it does not read could decide it, since a
// wrong destination in a consent question is worse than none.
func ReadCodexRoute(bodies ...string) (CodexRoute, error) {
	values := map[string]string{}
	var route CodexRoute
	for _, body := range bodies {
		if strings.Contains(body, `"""`) || strings.Contains(body, "'''") {
			return CodexRoute{}, errRoute
		}
		var table []string
		for raw := range strings.Lines(body) {
			line := strings.TrimSpace(raw)
			if line == "" || line[0] == '#' {
				continue
			}
			if line[0] == '[' {
				header, _, found := strings.Cut(line[1:], "]")
				// A bracket inside a quoted name ends the header too early.
				if path, ok := keyPath(header); found && ok {
					table = path
				} else {
					table = []string{"?"}
					if strings.Contains(line, "mcp_servers") || strings.Contains(line, "model_providers") {
						return CodexRoute{}, errRoute
					}
				}
				if len(table) > 1 && table[0] == "mcp_servers" && !slices.Contains(route.Servers, table[1]) {
					route.Servers = append(route.Servers, table[1])
				}
				continue
			}
			key, value, ok := strings.Cut(line, "=")
			path, valid := keyPath(key)
			if !ok || !valid {
				continue
			}
			full := append(slices.Clone(table), path...)
			if full[0] == "profile" || full[0] == "mcp_servers" && len(full) < 3 || full[0] == "model_providers" && len(full) < 3 {
				return CodexRoute{}, errRoute
			}
			if full[0] == "mcp_servers" && !slices.Contains(route.Servers, full[1]) {
				route.Servers = append(route.Servers, full[1])
			}
			name := strings.Join(full, "\x00")
			if name != "model_provider" && name != "openai_base_url" && name != "chatgpt_base_url" &&
				!(full[0] == "model_providers" && full[len(full)-1] == "base_url") {
				continue
			}
			text, rest, ok := stringValue(strings.TrimSpace(value))
			if !ok || rest != "" && rest[0] != '#' {
				return CodexRoute{}, errRoute
			}
			values[name] = text
		}
	}
	for _, name := range route.Servers {
		if !keyName.MatchString(name) {
			return CodexRoute{}, errors.New("an MCP server configured for Codex has a name Ina cannot switch off")
		}
	}
	slices.Sort(route.Servers)
	route.Provider = values["model_provider"]
	route.BaseURL = values["model_providers\x00"+route.Provider+"\x00base_url"]
	if route.Provider == "" || route.Provider == "openai" {
		for _, key := range []string{"openai_base_url", "chatgpt_base_url"} {
			if values[key] != "" {
				route.BaseURL = values[key]
				break
			}
		}
	}
	return route, nil
}
