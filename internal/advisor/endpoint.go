package advisor

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
)

// EndpointRequest names one OpenAI-compatible endpoint and one model. The
// address is HTTPS, or HTTP on this machine or a private network.
type EndpointRequest struct {
	URL   string
	Model string
	// Key is sent as a bearer token to this address only. It is never
	// printed or stored. Empty means that no key is sent.
	Key string
}

var endpointKey = regexp.MustCompile(`^[\x21-\x7e]{1,1000}$`)

// OpenEndpoint prepares a model behind an OpenAI-compatible endpoint. It
// contacts nothing: the first request is the first prompt, for which the
// caller owns consent.
func OpenEndpoint(r EndpointRequest) (*LocalModel, error) {
	base, err := parseEndpoint(r.URL, true)
	if err != nil {
		return nil, err
	}
	if len(r.Model) > 256 || !servedID.MatchString(r.Model) {
		return nil, errors.New("name the model as the endpoint does, with endpoint:MODEL")
	}
	if r.Key != "" && !endpointKey.MatchString(r.Key) {
		return nil, errors.New("the key for the endpoint is not valid")
	}
	u, _ := url.Parse(base)
	ip, err := netip.ParseAddr(u.Hostname())
	loopback := err == nil && ip.IsLoopback()
	server := endpointServer{openAIServer{base: base, product: productOther, client: remoteClient(u.Scheme == "https")}, r.Key}
	return &LocalModel{server: server, info: LocalModelInfo{
		Name: "endpoint/" + r.Model, id: r.Model, Endpoint: base, LAN: !loopback, Server: productOther, Kind: "endpoint", Seeded: true,
	}}, nil
}

// endpointServer adds a key and the variations hosted endpoints need.
type endpointServer struct {
	openAIServer
	key string
}

// bearer adds the key to requests for one host. Redirects are never followed.
type bearer struct {
	host, key string
	next      http.RoundTripper
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != b.host {
		return nil, errors.New("unexpected host")
	}
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.key)
	return b.next.RoundTrip(r)
}

// hiddenTokens leaves room for reasoning that hosted models count as output.
const hiddenTokens = 8192

func (s endpointServer) generate(ctx context.Context, info LocalModelInfo, g Generation) (GenerationResult, error) {
	client := *s.client
	if s.key != "" {
		u, err := url.Parse(s.base)
		if err != nil {
			return GenerationResult{}, err
		}
		client.Transport = bearer{u.Host, s.key, client.Transport}
	}
	body := map[string]any{
		"model": info.id, "stream": false, "max_tokens": g.MaxTokens + hiddenTokens, "temperature": 0, "seed": g.seed(),
		"messages": []map[string]string{{"role": "system", "content": g.System}, {"role": "user", "content": g.Prompt}},
	}
	if g.Schema != nil {
		body["response_format"] = map[string]any{"type": "json_schema", "json_schema": map[string]any{
			"name": "answer", "strict": true, "schema": g.Schema,
		}}
	}
	var response struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			Reason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			Prompt     int `json:"prompt_tokens"`
			Completion int `json:"completion_tokens"`
		} `json:"usage"`
	}
	post := func() error {
		return call(ctx, &client, "The endpoint", g.Timeout, 256<<10, http.MethodPost, s.base+"/v1/chat/completions", body, &response)
	}
	err := post()
	var rejected statusError
	if errors.As(err, &rejected) && rejected.code == http.StatusBadRequest {
		// Reasoning models of some vendors refuse these three settings.
		delete(body, "max_tokens")
		delete(body, "temperature")
		delete(body, "seed")
		body["max_completion_tokens"] = g.MaxTokens + hiddenTokens
		err = post()
	}
	if s.key != "" && errors.As(err, &rejected) && (rejected.code == http.StatusUnauthorized || rejected.code == http.StatusForbidden) {
		return GenerationResult{}, errors.New("the endpoint did not accept the key")
	}
	if err != nil {
		return GenerationResult{}, err
	}
	if len(response.Choices) != 1 || response.Choices[0].Reason == "" {
		return GenerationResult{}, errors.New("the endpoint did not confirm completion")
	}
	choice := response.Choices[0]
	return GenerationResult{
		Text: choice.Message.Content, PromptTokens: response.Usage.Prompt, OutputTokens: response.Usage.Completion,
		Truncated: choice.Reason == "length", Model: metadataModel(response.Model),
	}, nil
}

// metadataModel keeps a model name a provider reported when it is plain.
func metadataModel(name string) string {
	if len(name) > 128 || !servedID.MatchString(name) || strings.Contains(name, "://") {
		return ""
	}
	return name
}
