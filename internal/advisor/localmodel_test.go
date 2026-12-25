package advisor

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeOllama is a loopback server that records every request it receives.
func fakeOllama(t *testing.T, running string, generate func(body map[string]any) string) (*httptest.Server, *[]string) {
	t.Helper()
	var calls []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		var body map[string]any
		if r.Body != nil {
			data, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(data, &body)
		}
		switch r.URL.Path {
		case "/api/version":
			io.WriteString(w, `{"version":"0.0.1"}`)
		case "/api/tags":
			io.WriteString(w, `{"models":[{"name":"mid:14b"},{"name":"small:7b"},{"name":"hosted:cloud"},{"name":"proxy:latest","remote_host":"https://example.invalid"},{"name":"embed:latest"}]}`)
		case "/api/ps":
			if running == "" {
				io.WriteString(w, `{"models":[]}`)
			} else {
				io.WriteString(w, `{"models":[{"name":"`+running+`"}]}`)
			}
		case "/api/show":
			if body["model"] == "embed:latest" {
				io.WriteString(w, `{"capabilities":["embedding"],"model_info":{"general.architecture":"synthetic"}}`)
				return
			}
			io.WriteString(w, `{"capabilities":["completion"],"details":{"family":"synthetic","parameter_size":"14.8B","quantization_level":"Q4_K_M"},"model_info":{"general.architecture":"synthetic","synthetic.context_length":32768}}`)
		case "/api/generate":
			answer, _ := json.Marshal(map[string]any{
				"model": body["model"], "done": true, "done_reason": "stop", "response": generate(body),
				"prompt_eval_count": 321, "eval_count": 12,
			})
			w.Write(answer)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return server, &calls
}

func yes(string) (bool, error) { return true, nil }

func TestOpenLocalModelPrefersRunningAndNeverPulls(t *testing.T) {
	var seen map[string]any
	server, calls := fakeOllama(t, "mid:14b", func(body map[string]any) string { seen = body; return `{"ok":true}` })
	model, installed, err := OpenLocalModel(t.Context(), LocalRequest{Endpoint: server.URL, Confirm: yes})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(installed, []string{"embed:latest", "mid:14b", "small:7b"}) {
		t.Fatalf("eligible models = %v", installed)
	}
	info := model.Info()
	if info.Name != "mid:14b" || !info.WasRunning || info.ContextLength != 32768 || info.ParameterSize != "14.8B" || info.Quantization != "Q4_K_M" || info.LAN {
		t.Fatalf("info = %+v", info)
	}
	result, err := model.Generate(t.Context(), Generation{
		System: "system", Prompt: "prompt", Schema: map[string]any{"type": "object"}, ContextTokens: 4096, MaxTokens: 256, Timeout: time.Second,
	})
	if err != nil || result.Text != `{"ok":true}` || result.PromptTokens != 321 || result.OutputTokens != 12 || result.Truncated {
		t.Fatalf("result = %+v, %v", result, err)
	}
	options := seen["options"].(map[string]any)
	if seen["stream"] != false || seen["system"] != "system" || options["num_ctx"] != float64(4096) || options["num_predict"] != float64(256) ||
		options["temperature"] != float64(0) || seen["format"] == nil || seen["tools"] != nil {
		t.Fatalf("request = %v", seen)
	}
	if slices.ContainsFunc(*calls, func(call string) bool { return strings.Contains(call, "/api/pull") }) {
		t.Fatalf("a model download was requested: %v", *calls)
	}
}

func TestOpenLocalModelDegrades(t *testing.T) {
	server, calls := fakeOllama(t, "", func(map[string]any) string { return "{}" })
	if _, installed, err := OpenLocalModel(t.Context(), LocalRequest{Endpoint: server.URL, Confirm: yes}); !errors.Is(err, ErrNoLocalModel) || len(installed) != 3 {
		t.Fatalf("no running model: %v, %v", installed, err)
	}
	for _, name := range []string{"absent:1b", "hosted:cloud", "proxy:latest"} {
		if _, _, err := OpenLocalModel(t.Context(), LocalRequest{Endpoint: server.URL, Model: name, Confirm: yes}); !errors.Is(err, ErrNoLocalModel) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, _, err := OpenLocalModel(t.Context(), LocalRequest{Endpoint: server.URL, Model: "embed:latest", Confirm: yes}); err == nil || errors.Is(err, ErrNoLocalModel) {
		t.Fatalf("a model without text generation was accepted: %v", err)
	}
	model, _, err := OpenLocalModel(t.Context(), LocalRequest{Endpoint: server.URL, Model: "small:7b", Confirm: yes})
	if err != nil || model.Info().WasRunning {
		t.Fatalf("explicit installed model: %v", err)
	}
	if slices.ContainsFunc(*calls, func(call string) bool {
		return strings.Contains(call, "/api/pull") || strings.Contains(call, "/api/generate")
	}) {
		t.Fatalf("discovery pulled or ran a model: %v", *calls)
	}
	before := len(*calls)
	if _, _, err := OpenLocalModel(t.Context(), LocalRequest{Endpoint: server.URL, Confirm: func(string) (bool, error) { return false, nil }}); err == nil || len(*calls) != before {
		t.Fatalf("declined discovery still contacted the server: %v", err)
	}
	if _, _, err := OpenLocalModel(t.Context(), LocalRequest{Endpoint: server.URL}); err == nil || len(*calls) != before {
		t.Fatal("discovery without a consent callback")
	}
}

func TestOpenLocalModelEndpointRules(t *testing.T) {
	asked := 0
	confirm := func(string) (bool, error) { asked++; return true, nil }
	for _, r := range []LocalRequest{
		{Endpoint: "http://192.168.1.20:11434"},         // LAN without the LAN choice
		{Endpoint: "http://localhost:11434"},            // names are not accepted
		{Endpoint: "https://127.0.0.1:11434"},           // only plain local HTTP
		{Endpoint: "http://127.0.0.1:11434/v1"},         // no paths
		{Endpoint: "http://user@127.0.0.1:11434"},       // no credentials
		{Endpoint: "http://8.8.8.8:11434", LAN: true},   // public address
		{Endpoint: "http://169.254.169.254", LAN: true}, // link-local
	} {
		r.Confirm, r.Always = confirm, confirm
		if _, _, err := OpenLocalModel(t.Context(), r); err == nil || asked != 0 {
			t.Fatalf("%+v accepted or asked before validation: %v", r.Endpoint, err)
		}
	}
	// A private LAN address passes validation and asks before any request.
	var question string
	var said strings.Builder
	d := discovery{remote: func(bool) *http.Client {
		return &http.Client{Transport: fakeTransport(func(*http.Request) (*http.Response, error) {
			t.Fatal("request sent after consent was declined")
			return nil, nil
		})}
	}}
	_, _, err := openLocalModel(t.Context(), LocalRequest{Endpoint: "http://10.1.2.3", LAN: true, Confirm: func(string) (bool, error) {
		t.Fatal("a remote server used the question that --yes answers")
		return true, nil
	}, Always: func(q string) (bool, error) { question = q; return false, nil }, Say: func(text string) { said.WriteString(text) }}, d)
	if !strings.Contains(said.String(), "receives source excerpts over plain HTTP. Use only a server you trust") {
		t.Fatalf("notice = %q", said.String())
	}
	if err == nil || !strings.Contains(question, "http://10.1.2.3:11434") {
		t.Fatalf("LAN consent question = %q, %v", question, err)
	}
}

func TestGenerateRejectsUnconfirmedAnswers(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			io.WriteString(w, `{"version":"0.0.1"}`)
		case "/api/tags":
			io.WriteString(w, `{"models":[{"name":"small:7b"}]}`)
		case "/api/show":
			io.WriteString(w, `{"capabilities":["completion"],"model_info":{"general.architecture":"synthetic"}}`)
		default:
			io.WriteString(w, `{"model":"another:1b","done":true,"response":"{}"}`)
		}
	}))
	defer server.Close()
	model, _, err := OpenLocalModel(t.Context(), LocalRequest{Endpoint: server.URL, Model: "small:7b", Confirm: yes})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := model.Generate(t.Context(), Generation{Prompt: "p", ContextTokens: 4096, MaxTokens: 100, Timeout: time.Second}); err == nil {
		t.Fatal("an answer from another model was accepted")
	}
	for _, g := range []Generation{
		{ContextTokens: 4096, MaxTokens: 100, Timeout: time.Second},
		{Prompt: "p", ContextTokens: 100, MaxTokens: 100, Timeout: time.Second},
		{Prompt: "p", ContextTokens: 4096, MaxTokens: 100},
	} {
		if _, err := model.Generate(t.Context(), g); err == nil {
			t.Fatalf("invalid request accepted: %+v", g)
		}
	}
}
