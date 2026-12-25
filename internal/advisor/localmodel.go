package advisor

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

// ErrNoLocalModel reports that the selected Ollama service has no eligible
// model for the request. Callers should fall back to deterministic results.
var ErrNoLocalModel = errors.New("no eligible local model")

// LocalRequest selects one Ollama model under the advisor endpoint rules: a
// literal loopback address by default, a literal private LAN address only
// with LAN set. Confirm is asked before discovery. A model is never pulled.
type LocalRequest struct {
	Endpoint string
	LAN      bool
	Model    string
	Confirm  func(question string) (bool, error)
}

// LocalModelInfo describes the selected model from Ollama metadata. Zero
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
}

// LocalModel sends bounded prompts to one verified local model.
type LocalModel struct {
	server ollamaServer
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
}

// GenerationResult is untrusted model output with the counts Ollama reported.
type GenerationResult struct {
	Text         string
	PromptTokens int
	OutputTokens int
	Truncated    bool
}

// OpenLocalModel validates the endpoint, asks for discovery consent, lists
// eligible installed models and selects the requested one, or the eligible
// model that is already running. The second result lists eligible installed
// models so that callers can explain an ErrNoLocalModel.
func OpenLocalModel(ctx context.Context, r LocalRequest) (*LocalModel, []string, error) {
	return openLocalModel(ctx, r, ollamaClient())
}

func openLocalModel(ctx context.Context, r LocalRequest, client *http.Client) (*LocalModel, []string, error) {
	address := r.Endpoint
	if address == "" {
		address = localOllama
	}
	base, err := ollamaEndpoint(address, r.LAN)
	if err != nil {
		if r.LAN {
			return nil, nil, errors.New("the model endpoint must be an HTTP URL with a literal private LAN IP address")
		}
		return nil, nil, errors.New("the model endpoint must be an HTTP URL with a literal loopback IP address")
	}
	if r.Confirm == nil {
		return nil, nil, errors.New("Ollama discovery needs consent")
	}
	ok, err := r.Confirm(fmt.Sprintf("Check installed and running models and their capabilities at %s? This sends no source code.", base))
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return nil, nil, errors.New("Ollama discovery declined")
	}
	server := ollamaServer{base: base, client: client}
	installed, err := server.list(ctx, "/api/tags")
	if err != nil {
		return nil, nil, err
	}
	model, running := r.Model, false
	if model == "" {
		model = server.runningCompletion(installed)
		running = model != ""
	} else if !safeModel(model) {
		return nil, installed, errors.New("invalid model name")
	}
	if model == "" || !slices.Contains(installed, model) {
		return nil, installed, ErrNoLocalModel
	}
	info, err := server.describe(ctx, model)
	if err != nil {
		return nil, installed, err
	}
	info.Name, info.Endpoint, info.LAN, info.WasRunning = model, base, r.LAN, running
	return &LocalModel{server: server, info: info}, installed, nil
}

// Info returns metadata for reports.
func (m *LocalModel) Info() LocalModelInfo { return m.info }

// Generate runs one inference. The caller owns consent for the content.
func (m *LocalModel) Generate(ctx context.Context, g Generation) (GenerationResult, error) {
	if g.Prompt == "" || g.ContextTokens <= 0 || g.MaxTokens <= 0 || g.MaxTokens >= g.ContextTokens || g.Timeout <= 0 {
		return GenerationResult{}, errors.New("invalid generation request")
	}
	body := map[string]any{
		"model": m.info.Name, "stream": false, "prompt": g.Prompt,
		"options": map[string]any{"num_ctx": g.ContextTokens, "num_predict": g.MaxTokens, "temperature": 0, "seed": 1},
	}
	if g.System != "" {
		body["system"] = g.System
	}
	if g.Schema != nil {
		body["format"] = g.Schema
	}
	var response struct {
		Response   string `json:"response"`
		Done       bool   `json:"done"`
		DoneReason string `json:"done_reason"`
		Model      string `json:"model"`
		PromptEval int    `json:"prompt_eval_count"`
		Eval       int    `json:"eval_count"`
	}
	if err := m.server.request(ctx, g.Timeout, http.MethodPost, "/api/generate", body, &response); err != nil {
		return GenerationResult{}, err
	}
	if !response.Done || response.Model != m.info.Name {
		return GenerationResult{}, errors.New("Ollama did not confirm completion with the selected model")
	}
	return GenerationResult{
		Text: response.Response, PromptTokens: response.PromptEval, OutputTokens: response.Eval,
		Truncated: response.DoneReason == "length",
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
		Family: metadataLabel(response.Details.Family), ParameterSize: metadataLabel(response.Details.ParameterSize),
		Quantization: metadataLabel(response.Details.Quantization),
	}
	for key, value := range response.ModelInfo {
		if n, ok := value.(float64); ok && strings.HasSuffix(key, ".context_length") && n >= 1 && n <= 1<<24 {
			info.ContextLength = int(n)
		}
	}
	return info, nil
}

func metadataLabel(value string) string {
	if len(value) > 32 || !modelID.MatchString(value) {
		return ""
	}
	return value
}
