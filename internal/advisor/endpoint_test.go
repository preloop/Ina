package advisor

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEndpoint(t *testing.T) {
	var keys []string
	var bodies []map[string]any
	strict := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		keys, bodies = append(keys, r.Header.Get("Authorization")), append(bodies, body)
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		if strict && body["max_tokens"] != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"model":"synthetic-1-2027","choices":[{"message":{"content":"{\"findings\":[]}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":11,"completion_tokens":3}}`))
	}))
	defer server.Close()
	model, err := OpenEndpoint(EndpointRequest{URL: server.URL + "/v1", Model: "synthetic-1", Key: "synthetic-key"})
	if err != nil || model.Info().LAN || model.Info().Kind != "endpoint" || len(bodies) != 0 {
		t.Fatalf("open = %+v, %v, %d requests", model, err, len(bodies))
	}
	g := Generation{System: "s", Prompt: "p", Schema: map[string]any{"type": "object"}, ContextTokens: 4096, MaxTokens: 100, Timeout: 5 * time.Second, Seed: 7}
	answer, err := model.Generate(t.Context(), g)
	if err != nil || answer.Text != `{"findings":[]}` || answer.Model != "synthetic-1-2027" || answer.PromptTokens != 11 {
		t.Fatalf("answer = %+v, %v", answer, err)
	}
	if len(bodies) != 2 || bodies[0]["seed"] != float64(7) || bodies[1]["max_completion_tokens"] == nil || bodies[1]["temperature"] != nil {
		t.Fatalf("requests = %v", bodies)
	}
	for _, key := range keys {
		if key != "Bearer synthetic-key" {
			t.Errorf("key = %q", key)
		}
	}
	strict = false
	open, _ := OpenEndpoint(EndpointRequest{URL: server.URL, Model: "synthetic-1"})
	if _, err := open.Generate(t.Context(), g); err != nil || keys[len(keys)-1] != "" {
		t.Fatalf("without a key: %v, sent %q", err, keys[len(keys)-1])
	}
}

func TestEndpointRefusals(t *testing.T) {
	remote, err := OpenEndpoint(EndpointRequest{URL: "https://models.example.test/v1", Model: "vendor/model-1"})
	if err != nil || !remote.Info().LAN || remote.Info().Endpoint != "https://models.example.test:443" {
		t.Fatalf("a remote endpoint must ask for consent: %+v, %v", remote, err)
	}
	for _, r := range []EndpointRequest{
		{URL: "http://8.8.8.8", Model: "m"}, {URL: "https://169.254.169.254", Model: "m"}, {URL: "https://user:pass@example.test", Model: "m"},
		{URL: "https://example.test/v1?key=x", Model: "m"}, {URL: "https://example.test", Model: ""}, {URL: "https://example.test", Model: "m\n"},
		{URL: "https://example.test", Model: "m", Key: "a\r\nX: y"}, {URL: "file:///etc/passwd", Model: "m"},
	} {
		if model, err := OpenEndpoint(r); err == nil {
			t.Errorf("accepted %+v as %+v", r.URL, model.Info())
		} else if r.Key != "" && strings.Contains(err.Error(), r.Key) {
			t.Error("the error repeats the key")
		}
	}
}

func TestEndpointRefusesTheKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer server.Close()
	for key, want := range map[string]string{"synthetic-key": "did not accept the key", "": "Ina sends none"} {
		m, err := OpenEndpoint(EndpointRequest{URL: server.URL, Model: "m", Key: key})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.Generate(t.Context(), Generation{Prompt: "p", ContextTokens: 4096, MaxTokens: 10, Timeout: 5 * time.Second}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("key %t: %v", key != "", err)
		}
	}
}
