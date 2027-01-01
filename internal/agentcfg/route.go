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

// outside returns the first place of one of stop that is not inside quotes, or
// -1. A comment ends the search. ok is false when a quote stays open.
func outside(text, stop string) (at int, ok bool) {
	for index := 0; index < len(text); index++ {
		c := text[index]
		switch {
		case strings.IndexByte(stop, c) >= 0:
			return index, true
		case c == '#':
			return -1, true
		case c == '"' || c == '\'':
			for index++; index < len(text) && text[index] != c; index++ {
				if c == '"' && text[index] == '\\' {
					index++
				}
			}
			if index >= len(text) {
				return -1, false
			}
		}
	}
	return -1, true
}

// nesting returns how many arrays and inline tables text leaves open.
func nesting(text string) (open int, ok bool) {
	for {
		at, ok := outside(text, "[]{}")
		if !ok || at < 0 {
			return open, ok
		}
		if text[at] == '[' || text[at] == '{' {
			open++
		} else {
			open--
		}
		text = text[at+1:]
	}
}

// readHeader reads a [table] or [[table]] header.
func readHeader(line string) ([]string, bool) {
	line = line[1:]
	double := strings.HasPrefix(line, "[")
	line = strings.TrimPrefix(line, "[")
	end, ok := outside(line, "]")
	if !ok || end < 0 {
		return nil, false
	}
	path, ok := keyPath(line[:end])
	rest := line[end+1:]
	if double {
		if !strings.HasPrefix(rest, "]") {
			return nil, false
		}
		rest = rest[1:]
	}
	rest = strings.TrimSpace(rest)
	return path, ok && (rest == "" || rest[0] == '#')
}

// ReadCodexRoute reads only the keys that decide the destination. Later
// bodies win. It fails on every line it cannot read, since a wrong
// destination in a consent question is worse than none.
func ReadCodexRoute(bodies ...string) (CodexRoute, error) {
	values := map[string]string{}
	var route CodexRoute
	for _, body := range bodies {
		if strings.Contains(body, `"""`) || strings.Contains(body, "'''") {
			return CodexRoute{}, errRoute
		}
		var table []string
		// open counts the brackets of a value that goes on over several lines.
		open := 0
		for raw := range strings.Lines(body) {
			line := strings.TrimSpace(raw)
			if line == "" || line[0] == '#' {
				continue
			}
			if open > 0 {
				more, ok := nesting(line)
				if open += more; !ok || open < 0 {
					return CodexRoute{}, errRoute
				}
				continue
			}
			if line[0] == '[' {
				path, ok := readHeader(line)
				if !ok {
					return CodexRoute{}, errRoute
				}
				table = path
				if len(table) > 1 && table[0] == "mcp_servers" && !slices.Contains(route.Servers, table[1]) {
					route.Servers = append(route.Servers, table[1])
				}
				continue
			}
			equals, ok := outside(line, "=")
			if !ok || equals < 0 {
				return CodexRoute{}, errRoute
			}
			path, ok := keyPath(line[:equals])
			if !ok {
				return CodexRoute{}, errRoute
			}
			value := line[equals+1:]
			if open, ok = nesting(value); !ok || open < 0 {
				return CodexRoute{}, errRoute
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
		if open > 0 {
			return CodexRoute{}, errRoute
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
		route.BaseURL = values["openai_base_url"]
		// This address serves the account. Whether prompts follow it depends
		// on the version and the sign-in, so Ina does not guess.
		if route.BaseURL == "" && values["chatgpt_base_url"] != "" {
			return CodexRoute{}, errors.New("the configuration of Codex sets chatgpt_base_url without openai_base_url, so the destination is not known")
		}
	}
	return route, nil
}
