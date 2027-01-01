package advisor

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

// ErrNoLocalModel reports that the selected Ollama service has no eligible
// model for the request. Callers should fall back to deterministic results.
var ErrNoLocalModel = errors.New("no eligible local model")

// LocalRequest selects one model. Without an endpoint Ina looks for servers
// on this machine. An endpoint is a literal loopback address, or with LAN set
// a server on another machine, or behind a tunnel to one.
type LocalRequest struct {
	Endpoint string
	LAN      bool
	Model    string
	// Data names what inference will send, for the consent questions.
	Data string
	// Menu asks even when a model is already loaded, if Ask is set.
	Menu bool
	// Confirm asks before anything is contacted on this machine.
	Confirm func(question string) (bool, error)
	// Always asks before a remote server, a lookup, a download or an
	// installation. It must reach a person. Nil means no.
	Always func(question string) (bool, error)
	// Ask reads one line. Nil means nobody can answer.
	Ask func(prompt string) (string, error)
	Say func(text string)
}

// LocalModelInfo describes the selected model from the metadata of its server.
// LAN means that the server is not known to be on this machine. Zero
// values mean the service did not report the field.
type LocalModelInfo struct {
	Name          string `json:"name"`
	Endpoint      string `json:"endpoint"`
	LAN           bool   `json:"lan"`
	Family        string `json:"family,omitempty"`
	ParameterSize string `json:"parameter_size,omitempty"`
	Quantization  string `json:"quantization,omitempty"`
	ContextLength int    `json:"context_length,omitempty"`
	WasRunning    bool   `json:"was_running"`
	Server        string `json:"server,omitempty"`
	// Kind is the way the model is reached: local, claude, codex or endpoint.
	Kind string `json:"kind,omitempty"`
	// Version is the version of the command-line tool that was run.
	Version string `json:"version,omitempty"`
	// Digest identifies the model file, when the server reports one.
	Digest string `json:"digest,omitempty"`
	// Seeded means that the seed of a run reaches the model.
	Seeded bool `json:"seeded"`

	id       string
	thinking bool
}

// Transport says how content reaches the server, for consent and reports.
func (i LocalModelInfo) Transport() string {
	if strings.HasPrefix(i.Endpoint, "http:") {
		return "plain HTTP"
	}
	return "HTTPS"
}

// LocalModel sends bounded prompts to one verified local model.
type LocalModel struct {
	server modelServer
	info   LocalModelInfo
}

// Generation is one bounded request. Schema constrains the answer to JSON.
type Generation struct {
	System        string
	Prompt        string
	Schema        map[string]any
	ContextTokens int
	MaxTokens     int
	Timeout       time.Duration
	// Seed is used by servers that accept one. 0 means 1.
	Seed int
}

func (g Generation) seed() int { return max(g.Seed, 1) }

// GenerationResult is untrusted model output with the counts the server or
// tool reported.
type GenerationResult struct {
	Text         string
	PromptTokens int
	OutputTokens int
	Truncated    bool
	// Model is the name the provider reported for the model that answered.
	Model string
	// CostUSD is the cost the tool reported. Nil means it reported none.
	CostUSD *float64
	// ToolAttempts counts refused tool calls of a command-line tool.
	ToolAttempts int
	// OwnPrompt means the count includes instructions the tool added itself,
	// so it cannot be compared with the context Ina planned for.
	OwnPrompt bool
}

// OpenLocalModel finds and selects a model as described in LocalRequest: the
// requested one, or the eligible model that is already loaded, or one the
// user picks. The second result lists eligible installed models so that
// callers can explain an ErrNoLocalModel.
func OpenLocalModel(ctx context.Context, r LocalRequest) (*LocalModel, []string, error) {
	return openLocalModel(ctx, r, localDiscovery())
}

func openLocalModel(ctx context.Context, r LocalRequest, d discovery) (*LocalModel, []string, error) {
	model, installed, err := d.connect(ctx, r)
	if errors.Is(err, errBack) {
		err = errors.New("no model was chosen")
	}
	return model, installed, err
}

// Info returns metadata for reports.
func (m *LocalModel) Info() LocalModelInfo { return m.info }

// Generate runs one inference. The caller owns consent for the content.
func (m *LocalModel) Generate(ctx context.Context, g Generation) (GenerationResult, error) {
	if g.Prompt == "" || g.ContextTokens <= 0 || g.MaxTokens <= 0 || g.MaxTokens >= g.ContextTokens || g.Timeout <= 0 {
		return GenerationResult{}, errors.New("invalid generation request")
	}
	return m.server.generate(ctx, m.info, g)
}

// Placement says where a loaded model really is, as Ollama reports it. It is
// empty when the server does not say.
func (m *LocalModel) Placement(ctx context.Context) string {
	server, ok := m.server.(ollamaServer)
	if !ok {
		return ""
	}
	if loaded, ok := server.loaded(ctx)[m.info.Name]; ok {
		return loaded.placement()
	}
	return ""
}

func (s ollamaServer) generate(ctx context.Context, info LocalModelInfo, g Generation) (GenerationResult, error) {
	body := map[string]any{
		"model": info.Name, "stream": false, "prompt": g.Prompt,
		"options": map[string]any{"num_ctx": g.ContextTokens, "num_predict": g.MaxTokens, "temperature": 0, "seed": g.seed()},
	}
	if g.System != "" {
		body["system"] = g.System
	}
	if g.Schema != nil {
		body["format"] = g.Schema
	}
	if info.thinking {
		// A hidden reasoning trace would use up the bounded answer.
		body["think"] = false
	}
	var response struct {
		Response   string `json:"response"`
		Done       bool   `json:"done"`
		DoneReason string `json:"done_reason"`
		Model      string `json:"model"`
		PromptEval int    `json:"prompt_eval_count"`
		Eval       int    `json:"eval_count"`
	}
	if err := s.request(ctx, g.Timeout, http.MethodPost, "/api/generate", body, &response); err != nil {
		return GenerationResult{}, err
	}
	if !response.Done || response.Model != info.Name {
		return GenerationResult{}, errors.New("Ollama did not confirm completion with the selected model")
	}
	return GenerationResult{
		Text: response.Response, PromptTokens: response.PromptEval, OutputTokens: response.Eval,
		Truncated: response.DoneReason == "length", Model: response.Model,
	}, nil
}

// describe confirms an installed, non-remote text generation model and reads
// its size metadata. It sends no prompt.
func (s ollamaServer) describe(ctx context.Context, model string) (LocalModelInfo, error) {
	var response struct {
		Capabilities []string `json:"capabilities"`
		RemoteHost   string   `json:"remote_host"`
		Remote       string   `json:"remote_model"`
		Details      struct {
			Family        string `json:"family"`
			ParameterSize string `json:"parameter_size"`
			Quantization  string `json:"quantization_level"`
		} `json:"details"`
		ModelInfo map[string]any `json:"model_info"`
	}
	if err := s.request(ctx, 5*time.Second, http.MethodPost, "/api/show", map[string]string{"model": model}, &response); err != nil {
		return LocalModelInfo{}, err
	}
	architecture, _ := response.ModelInfo["general.architecture"].(string)
	if response.RemoteHost != "" || response.Remote != "" || architecture == "" {
		return LocalModelInfo{}, errors.New("Ollama did not confirm an installed local model")
	}
	if len(response.Capabilities) > 0 && !slices.Contains(response.Capabilities, "completion") {
		return LocalModelInfo{}, errors.New("model does not support text generation")
	}
	info := LocalModelInfo{
		Name: model, id: model, thinking: slices.Contains(response.Capabilities, "thinking"),
		Family: metadataLabel(response.Details.Family), ParameterSize: metadataLabel(response.Details.ParameterSize),
		Quantization: metadataLabel(response.Details.Quantization),
		Kind:         "local", Seeded: true,
	}
	for key, value := range response.ModelInfo {
		if n, ok := value.(float64); ok && strings.HasSuffix(key, ".context_length") && n >= 1 && n <= 1<<24 {
			info.ContextLength = int(n)
		}
	}
	return info, nil
}

// Identify adds the digest of the model file to the metadata, so that a
// report can name exactly what ran. Servers other than Ollama report none.
func (m *LocalModel) Identify(ctx context.Context) {
	if server, ok := m.server.(ollamaServer); ok {
		m.info.Digest = server.digest(ctx, m.info.Name)
	}
}

// digest reads the identity of an installed model from the model list. It is
// empty when the server does not give a well-formed one.
func (s ollamaServer) digest(ctx context.Context, model string) string {
	var response struct {
		Models []struct {
			Name   string `json:"name"`
			Digest string `json:"digest"`
		} `json:"models"`
	}
	if s.request(ctx, 5*time.Second, http.MethodGet, "/api/tags", nil, &response) != nil {
		return ""
	}
	for _, m := range response.Models {
		if m.Name == model && digestText.MatchString(m.Digest) {
			return m.Digest
		}
	}
	return ""
}

var digestText = regexp.MustCompile(`^(sha256:)?[0-9a-f]{64}$`)

func metadataLabel(value string) string {
	if len(value) > 32 || !modelID.MatchString(value) {
		return ""
	}
	return value
}
