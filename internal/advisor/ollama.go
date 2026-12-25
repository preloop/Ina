package advisor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"ina.sh/ina/internal/privacy"
)

var (
	privateRanges = []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12"),
		netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("fc00::/7"),
	}
	modelID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*(:[a-zA-Z0-9][a-zA-Z0-9._-]*)?$`)
)

func safeModel(name string) bool {
	return len(name) <= 64 && !privacy.Sensitive(name) && modelID.MatchString(name)
}

func ollamaEndpoint(address string, lan bool) (string, error) {
	invalid := errors.New("invalid Ollama endpoint")
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" || u.User != nil || (u.Path != "" && u.Path != "/") ||
		u.RawPath != "" || u.RawQuery != "" || u.ForceQuery || strings.Contains(address, "#") {
		return "", invalid
	}
	ip, err := netip.ParseAddr(u.Hostname())
	if err != nil || ip.Zone() != "" {
		return "", invalid
	}
	ip = ip.Unmap()
	allowed := !lan && ip.IsLoopback()
	if lan {
		allowed = slices.ContainsFunc(privateRanges, func(prefix netip.Prefix) bool { return prefix.Contains(ip) })
	}
	if !allowed {
		return "", invalid
	}
	port := u.Port()
	if port == "" {
		port = "11434"
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return "", invalid
	}
	return "http://" + net.JoinHostPort(ip.String(), strconv.FormatUint(n, 10)), nil
}

func ollamaClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext:            (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
			DisableKeepAlives:      true,
			DisableCompression:     true,
			MaxResponseHeaderBytes: 16 << 10,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type ollamaServer struct {
	base   string
	client *http.Client
}

func (s ollamaServer) models(ctx context.Context) ([]string, error) {
	names, err := s.list(ctx, "/api/tags")
	return menuModels(names, ""), err
}

func (s ollamaServer) list(ctx context.Context, path string) ([]string, error) {
	var response struct {
		Models *[]struct {
			Model      string `json:"model"`
			Name       string `json:"name"`
			RemoteHost string `json:"remote_host"`
			Remote     string `json:"remote_model"`
		} `json:"models"`
	}
	if err := s.request(ctx, 5*time.Second, http.MethodGet, path, nil, &response); err != nil {
		return nil, err
	}
	if response.Models == nil {
		return nil, errors.New("Ollama returned an invalid installed model list")
	}
	var names []string
	cloud := make(map[string]bool)
	for _, model := range *response.Models {
		if model.RemoteHost != "" || model.Remote != "" {
			cloud[model.Model] = true
			cloud[model.Name] = true
		}
	}
	for _, model := range *response.Models {
		name := model.Model
		if name == "" {
			name = model.Name
		}
		if model.Name != "" && model.Name != name {
			continue
		}
		lower := strings.ToLower(name)
		if safeModel(name) && !strings.Contains(lower, "cloud") && !strings.Contains(lower, "cyber") && !cloud[name] {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	return names, nil
}

func menuModels(names []string, preferred string) []string {
	const limit = 40
	if len(names) <= limit {
		return names
	}
	menu := slices.Clone(names[:limit])
	slot := limit - 1
	for _, id := range []string{preferred, defaultModel} {
		if id == "" || slices.Contains(menu, id) || !slices.Contains(names, id) {
			continue
		}
		for menu[slot] == preferred || menu[slot] == defaultModel {
			slot--
		}
		menu[slot] = id
		slot--
	}
	return menu
}

func (s ollamaServer) pull(ctx context.Context, model string) error {
	var response struct {
		Status string `json:"status"`
	}
	if err := s.request(ctx, time.Hour, http.MethodPost, "/api/pull", map[string]any{
		"model": model, "stream": false,
	}, &response); err != nil {
		return err
	}
	if response.Status != "success" {
		return errors.New("Ollama did not confirm the model download")
	}
	return nil
}

// Inspect only eligible installed models. A missing or older metadata API
// leaves manual selection available. No prompts are sent during discovery.
func (s ollamaServer) runningCompletion(installed []string) string {
	if len(installed) == 0 {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	running, err := s.list(ctx, "/api/ps")
	if err != nil {
		return ""
	}
	for _, name := range running {
		if !slices.Contains(installed, name) {
			continue
		}
		capabilities, err := s.localCapabilities(ctx, name)
		if err == nil && slices.Contains(capabilities, "completion") {
			return name
		}
	}
	return ""
}

func (s ollamaServer) checkLocalModel(ctx context.Context, model string) error {
	caps, err := s.localCapabilities(ctx, model)
	if err == nil && len(caps) > 0 && !slices.Contains(caps, "completion") {
		return errors.New("model does not support text generation")
	}
	return err
}

func (s ollamaServer) localCapabilities(ctx context.Context, model string) ([]string, error) {
	var response struct {
		Capabilities []string `json:"capabilities"`
		RemoteHost   string   `json:"remote_host"`
		Remote       string   `json:"remote_model"`
		ModelInfo    struct {
			Architecture string `json:"general.architecture"`
		} `json:"model_info"`
	}
	if err := s.request(ctx, 5*time.Second, http.MethodPost, "/api/show", map[string]string{
		"model": model,
	}, &response); err != nil {
		return nil, err
	}
	if response.RemoteHost != "" || response.Remote != "" || response.ModelInfo.Architecture == "" {
		return nil, errors.New("Ollama did not confirm an installed local model")
	}
	return response.Capabilities, nil
}

func (s ollamaServer) priorities(ctx context.Context, model string, results []controlResult) ([]string, error) {
	var response struct {
		Response string `json:"response"`
		Done     bool   `json:"done"`
		Model    string `json:"model"`
	}
	if err := s.request(ctx, 2*time.Minute, http.MethodPost, "/api/generate", map[string]any{
		"model": model, "stream": false,
		"options": map[string]any{"num_predict": 8192},
		"format": map[string]any{
			"type": "object", "required": []string{"priority"}, "additionalProperties": false,
			"properties": map[string]any{"priority": map[string]any{
				"type": "array", "items": map[string]string{"type": "string"},
			}},
		},
		"prompt": rankingPrompt(results),
	}, &response); err != nil {
		return nil, err
	}
	if !response.Done || response.Model != model {
		return nil, errors.New("Ollama did not confirm completion with the selected model")
	}
	priorities, err := parsePriorities(response.Response, results)
	if err != nil {
		return nil, errors.New("Ollama returned invalid control priorities")
	}
	return priorities, nil
}

func (s ollamaServer) request(ctx context.Context, timeout time.Duration, method, path string, body any, dst any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var input io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		input = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.base+path, input)
	if err != nil {
		return errors.New("invalid Ollama request")
	}
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := s.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("could not reach the selected Ollama endpoint")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New("Ollama rejected the request")
	}
	const limit = 128 << 10
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("could not read the Ollama response")
	}
	if len(data) > limit || json.Unmarshal(data, dst) != nil {
		return errors.New("Ollama returned an invalid or oversized response")
	}
	return nil
}
