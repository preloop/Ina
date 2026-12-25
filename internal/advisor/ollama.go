package advisor

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	// Private networks, unique local IPv6 and the shared range VPN overlays use.
	privateRanges = []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12"),
		netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("fc00::/7"),
		netip.MustParsePrefix("100.64.0.0/10"),
	}
	hostName = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?$`)
	modelID  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*(:[a-zA-Z0-9][a-zA-Z0-9._-]*)?$`)
)

func safeModel(name string) bool {
	return len(name) <= 64 && !privacy.Sensitive(name) && modelID.MatchString(name)
}

var errRemoteAddress = errors.New("plain HTTP is allowed only to an address on a private network. Use HTTPS, or an SSH tunnel to a loopback port")

// parseEndpoint validates the address of a model server. A local endpoint is
// a literal loopback address over HTTP. A remote one is an HTTPS URL, or an
// HTTP URL whose host is on a private network. Remote names are resolved and
// checked again on every connection.
func parseEndpoint(address string, remote bool) (string, error) {
	invalid := errors.New("invalid model server endpoint")
	u, err := url.Parse(address)
	if err != nil || u.User != nil || u.Host == "" || u.RawPath != "" || u.RawQuery != "" || u.ForceQuery || strings.Contains(address, "#") {
		return "", invalid
	}
	if p := strings.TrimSuffix(u.Path, "/"); p != "" && (!remote || p != "/v1") {
		return "", invalid
	}
	if u.Scheme != "http" && (!remote || u.Scheme != "https") {
		return "", invalid
	}
	host := u.Hostname()
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		if ip.Zone() != "" || !remote && !ip.IsLoopback() {
			return "", invalid
		}
		if remote && !remoteAllowed(ip, u.Scheme == "https") {
			if ip.IsGlobalUnicast() {
				return "", errRemoteAddress
			}
			return "", invalid
		}
		host = ip.String()
	} else if !remote || len(host) > 253 || !hostName.MatchString(host) {
		return "", invalid
	}
	port := u.Port()
	if port == "" {
		port = "11434"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return "", invalid
	}
	return u.Scheme + "://" + net.JoinHostPort(host, strconv.FormatUint(n, 10)), nil
}

// remoteAllowed decides which addresses a remote server may have. Link-local
// addresses, where cloud metadata services live, are never allowed.
func remoteAllowed(ip netip.Addr, encrypted bool) bool {
	ip = ip.Unmap()
	if ip.IsLoopback() || slices.ContainsFunc(privateRanges, func(p netip.Prefix) bool { return p.Contains(ip) }) {
		return true
	}
	return encrypted && ip.IsGlobalUnicast()
}

func ollamaClient() *http.Client {
	return modelClient((&net.Dialer{Timeout: 3 * time.Second}).DialContext)
}

// remoteClient checks the address behind a name on every connection, so that
// a name cannot move plain HTTP off the private network.
func remoteClient(encrypted bool) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	return modelClient(func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		return dialAllowed(addresses, encrypted, func(ip netip.Addr) (net.Conn, error) {
			return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		})
	})
}

func dialAllowed(addresses []netip.Addr, encrypted bool, dial func(netip.Addr) (net.Conn, error)) (net.Conn, error) {
	err := errRemoteAddress
	for _, ip := range addresses {
		if !remoteAllowed(ip, encrypted) {
			continue
		}
		var conn net.Conn
		if conn, err = dial(ip.Unmap()); err == nil {
			return conn, nil
		}
	}
	return nil, err
}

func modelClient(dial func(context.Context, string, string) (net.Conn, error)) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext:            dial,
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

func (s ollamaServer) address() string { return s.base }

func (s ollamaServer) installed(ctx context.Context) ([]string, error) {
	return s.list(ctx, "/api/tags")
}

func (s ollamaServer) running(ctx context.Context, installed []string) string {
	return s.runningCompletion(ctx, installed)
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

// pull asks the server to download one model and reports the bytes that have
// arrived over all layers.
func (s ollamaServer) pull(ctx context.Context, model string, progress func(bytes uint64)) error {
	ctx, cancel := context.WithTimeout(ctx, pullLimit)
	defer cancel()
	res, err := send(ctx, s.client, "Ollama", http.MethodPost, s.base+"/api/pull", map[string]any{"model": model, "stream": true})
	if err != nil {
		return err
	}
	defer res.Body.Close()
	unconfirmed := errors.New("Ollama did not confirm the model download")
	lines := bufio.NewScanner(res.Body)
	arrived, done := map[string]uint64{}, false
	for lines.Scan() {
		var event struct {
			Status    string `json:"status"`
			Error     string `json:"error"`
			Digest    string `json:"digest"`
			Total     uint64 `json:"total"`
			Completed uint64 `json:"completed"`
		}
		if json.Unmarshal(lines.Bytes(), &event) != nil {
			return unconfirmed
		}
		if event.Error != "" {
			// The text is untrusted. Only this known cause is passed on.
			if strings.Contains(event.Error, "requires a newer version of Ollama") {
				return errOldOllama
			}
			return unconfirmed
		}
		done = event.Status == "success"
		if event.Completed > 0 && event.Completed <= event.Total && event.Total < 1<<50 && len(arrived) < 1<<14 {
			arrived[event.Digest] = event.Completed
			var sum uint64
			for _, n := range arrived {
				sum += n
			}
			progress(sum)
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if lines.Err() != nil || !done {
		return unconfirmed
	}
	return nil
}

const pullLimit = 6 * time.Hour

var errOldOllama = errors.New("this Ollama server is too old for the model. Update it from " + ollamaHome + " and try again")

// Inspect only eligible installed models. A missing or older metadata API
// leaves manual selection available. No prompts are sent during discovery.
func (s ollamaServer) runningCompletion(ctx context.Context, installed []string) string {
	if len(installed) == 0 {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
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
		"format":  rankingSchema(),
		"prompt":  rankingPrompt(results),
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
	limit := int64(128 << 10)
	if path == "/api/show" {
		// The metadata lists every tensor of the model.
		limit = 4 << 20
	}
	return call(ctx, s.client, "Ollama", timeout, limit, method, s.base+path, body, dst)
}

// statusError reports an HTTP status other than 200 without the response text.
type statusError struct {
	server string
	code   int
}

func (e statusError) Error() string {
	if e.code == http.StatusUnauthorized || e.code == http.StatusForbidden {
		return e.server + " asked for credentials. Ina sends none"
	}
	return e.server + " rejected the request"
}

var errInvalidResponse = errors.New("returned an invalid or oversized response")

// call sends one bounded JSON request. Errors never repeat what the server sent.
func call(ctx context.Context, client *http.Client, server string, timeout time.Duration, limit int64, method, address string, body, dst any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	res, err := send(ctx, client, server, method, address, body)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("could not read the response of %s", server)
	}
	if int64(len(data)) > limit || json.Unmarshal(data, dst) != nil {
		return fmt.Errorf("%s %w", server, errInvalidResponse)
	}
	return nil
}

func send(ctx context.Context, client *http.Client, server, method, address string, body any) (*http.Response, error) {
	var input io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		input = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, address, input)
	if err != nil {
		return nil, errors.New("invalid model server request")
	}
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, errRemoteAddress) {
			return nil, errRemoteAddress
		}
		return nil, errors.New("could not reach the selected model endpoint")
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, statusError{server, res.StatusCode}
	}
	return res, nil
}
