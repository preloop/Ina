package advisor

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
)

// modelServer is a server that lists models and answers one bounded prompt
// at a time. Everything it returns is untrusted.
type modelServer interface {
	address() string
	installed(context.Context) ([]string, error)
	running(context.Context, []string) string
	describe(context.Context, string) (LocalModelInfo, error)
	generate(context.Context, LocalModelInfo, Generation) (GenerationResult, error)
}

// openAIServer speaks the OpenAI-compatible API that LM Studio, llama.cpp,
// vLLM, SGLang and others offer. Ina sends no key.
type openAIServer struct {
	base    string
	product string
	client  *http.Client
}

type servedModel struct {
	id           string
	label        string
	quantization string
	parameters   string
	context      int
	loaded       bool
}

var servedID = regexp.MustCompile(`^[a-zA-Z0-9/][a-zA-Z0-9._/@:+-]*$`)

// servedLabel is the short name used in menus and reports. Some servers use
// the path of a local file as the model ID.
func servedLabel(id string) string { return path.Base(id) }

func eligibleServed(id string) bool {
	lower := strings.ToLower(id)
	for _, word := range []string{"cloud", "cyber", "embed", "rerank"} {
		if strings.Contains(lower, word) {
			return false
		}
	}
	return len(id) <= 256 && servedID.MatchString(id) && safeModel(servedLabel(id))
}

func (s openAIServer) address() string { return s.base }

func (s openAIServer) request(ctx context.Context, timeout time.Duration, method, path string, body, dst any) error {
	return call(ctx, s.client, "The model server", timeout, 128<<10, method, s.base+path, body, dst)
}

// catalog lists what the server offers. The second result is the owner the
// server names, which often identifies the product.
func (s openAIServer) catalog(ctx context.Context) ([]servedModel, string, error) {
	var response struct {
		Object string `json:"object"`
		Data   *[]struct {
			ID     string `json:"id"`
			Owner  string `json:"owned_by"`
			Window int    `json:"max_model_len"`
			Meta   struct {
				Context    int     `json:"n_ctx"`
				Parameters float64 `json:"n_params"`
				Type       string  `json:"ftype"`
			} `json:"meta"`
			Status struct {
				Value string `json:"value"`
			} `json:"status"`
		} `json:"data"`
	}
	if err := s.request(ctx, 5*time.Second, http.MethodGet, "/v1/models", nil, &response); err != nil {
		return nil, "", err
	}
	if response.Data == nil || response.Object != "list" {
		return nil, "", errors.New("the model server returned an invalid model list")
	}
	var models []servedModel
	owner := ""
	for _, m := range *response.Data {
		if owner == "" {
			owner = m.Owner
		}
		if !eligibleServed(m.ID) {
			continue
		}
		model := servedModel{id: m.ID, label: servedLabel(m.ID), loaded: m.Status.Value == "" || m.Status.Value == "loaded"}
		for _, n := range []int{m.Meta.Context, m.Window} {
			if n >= 1 && n <= 1<<24 {
				model.context = n
				break
			}
		}
		model.quantization = metadataLabel(strings.NewReplacer(" - Small", "_S", " - Medium", "_M", " - Large", "_L").Replace(m.Meta.Type))
		if m.Meta.Parameters >= 1e6 && m.Meta.Parameters < 1e15 {
			model.parameters = fmt.Sprintf("%.1fB", m.Meta.Parameters/1e9)
		}
		models = append(models, model)
	}
	if s.product == productLMStudio || s.product == "" {
		if refined, ok := s.lmStudio(ctx); ok {
			return refined, productLMStudio, nil
		}
	}
	return models, owner, nil
}

// lmStudio reads LM Studio's own list, which also says what is loaded.
func (s openAIServer) lmStudio(ctx context.Context) ([]servedModel, bool) {
	var response struct {
		Data *[]struct {
			ID           string `json:"id"`
			Type         string `json:"type"`
			State        string `json:"state"`
			Quantization string `json:"quantization"`
			Maximum      int    `json:"max_context_length"`
			Loaded       int    `json:"loaded_context_length"`
		} `json:"data"`
	}
	if s.request(ctx, 5*time.Second, http.MethodGet, "/api/v0/models", nil, &response) != nil || response.Data == nil {
		return nil, false
	}
	var models []servedModel
	for _, m := range *response.Data {
		if !eligibleServed(m.ID) || m.Type != "llm" && m.Type != "vlm" {
			continue
		}
		model := servedModel{id: m.ID, label: servedLabel(m.ID), loaded: m.State == "loaded", quantization: metadataLabel(m.Quantization)}
		if window := max(m.Loaded, 0); window > 0 && window <= 1<<24 {
			model.context = window
		} else if m.Maximum > 0 && m.Maximum <= 1<<24 {
			model.context = m.Maximum
		}
		models = append(models, model)
	}
	return models, true
}

func (s openAIServer) installed(ctx context.Context) ([]string, error) {
	models, _, err := s.catalog(ctx)
	var ids []string
	for _, m := range models {
		ids = append(ids, m.id)
	}
	slices.Sort(ids)
	return slices.Compact(ids), err
}

func (s openAIServer) running(ctx context.Context, installed []string) string {
	models, _, err := s.catalog(ctx)
	if err != nil {
		return ""
	}
	for _, m := range models {
		if m.loaded && slices.Contains(installed, m.id) {
			return m.id
		}
	}
	return ""
}

func (s openAIServer) describe(ctx context.Context, id string) (LocalModelInfo, error) {
	models, _, err := s.catalog(ctx)
	if err != nil {
		return LocalModelInfo{}, err
	}
	for _, m := range models {
		if m.id == id {
			return LocalModelInfo{Name: m.label, id: m.id, Kind: "local", Seeded: true, ParameterSize: m.parameters, Quantization: m.quantization, ContextLength: m.context}, nil
		}
	}
	return LocalModelInfo{}, errors.New("the model server no longer offers the selected model")
}

func (s openAIServer) generate(ctx context.Context, info LocalModelInfo, g Generation) (GenerationResult, error) {
	messages := []map[string]string{}
	if g.System != "" {
		messages = append(messages, map[string]string{"role": "system", "content": g.System})
	}
	body := map[string]any{
		"model": info.id, "stream": false, "messages": append(messages, map[string]string{"role": "user", "content": g.Prompt}),
		"max_tokens": g.MaxTokens, "temperature": 0, "seed": g.seed(),
	}
	if g.Schema != nil {
		body["response_format"] = map[string]any{"type": "json_schema", "json_schema": map[string]any{
			"name": "answer", "strict": true, "schema": g.Schema,
		}}
	}
	// A hidden reasoning trace would use up the bounded answer. Only servers
	// known to accept the setting receive it.
	switch s.product {
	case productLlama, productVLLM, productSGLang:
		body["chat_template_kwargs"] = map[string]any{"enable_thinking": false}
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
	if err := s.request(ctx, g.Timeout, http.MethodPost, "/v1/chat/completions", body, &response); err != nil {
		return GenerationResult{}, err
	}
	if len(response.Choices) != 1 || response.Choices[0].Reason == "" ||
		response.Model != "" && servedLabel(response.Model) != info.Name {
		return GenerationResult{}, errors.New("the model server did not confirm completion with the selected model")
	}
	choice := response.Choices[0]
	return GenerationResult{
		Text: choice.Message.Content, PromptTokens: response.Usage.Prompt, OutputTokens: response.Usage.Completion,
		Truncated: choice.Reason == "length", Model: metadataModel(response.Model),
	}, nil
}

// identify finds out which API answers at base. It sends no prompt.
func identify(ctx context.Context, client *http.Client, base, hint string) (modelServer, string, error) {
	if hint == "" || hint == productOllama {
		var version struct {
			Version string `json:"version"`
		}
		ollama := ollamaServer{base: base, client: client}
		err := ollama.request(ctx, 5*time.Second, http.MethodGet, "/api/version", nil, &version)
		if err == nil && version.Version != "" {
			return ollama, productOllama, nil
		}
		var rejected statusError
		if err != nil && !errors.As(err, &rejected) && !errors.Is(err, errInvalidResponse) {
			return nil, "", err
		}
	}
	server := openAIServer{base: base, product: hint, client: client}
	_, owner, err := server.catalog(ctx)
	if err != nil {
		return nil, "", err
	}
	switch owner {
	case "llamacpp":
		server.product = productLlama
	case "vllm":
		server.product = productVLLM
	case "sglang":
		server.product = productSGLang
	case productLMStudio:
		server.product = productLMStudio
	}
	if server.product == "" || server.product == productOllama {
		server.product = productOther
	}
	return server, server.product, nil
}
