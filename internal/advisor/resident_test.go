package advisor

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestPreferRunningCompletion(t *testing.T) {
	var calls []string
	d, _ := mockDiscovery(t, nil)
	d.installed = func(string) bool { return false }
	d.reachable = true
	d.client.Transport = fakeTransport(func(r *http.Request) (*http.Response, error) {
		var data struct {
			Model     string
			KeepAlive *int `json:"keep_alive"`
		}
		if r.Body != nil {
			if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
				t.Fatal(err)
			}
		}
		calls = append(calls, r.URL.Path+data.Model)
		var body string
		switch r.URL.Path {
		case "/api/version":
			body = `{"version":"0.0.1"}`
		case "/api/tags":
			body = `{"models":[{"name":"a"},{"name":"b"},{"name":"c"},{"name":"qwen4:35b-a3b"}]}`
		case "/api/ps":
			body = `{"models":[{"name":"a"},{"name":"b"},{"name":"c"},{"name":"unlisted"}]}`
		case "/api/show":
			switch data.Model {
			case "a":
				body = `{"model_info":{"general.architecture":"fixture"},"capabilities":["embedding"]}`
			case "b":
				body = `{"model_info":{"general.architecture":"fixture"},"remote_model":"remote","capabilities":["completion"]}`
			case "c":
				body = `{"model_info":{"general.architecture":"fixture"},"capabilities":["completion"]}`
			default:
				t.Fatal(data.Model)
			}
		case "/api/generate":
			if data.Model != "c" || data.KeepAlive != nil {
				t.Fatal("overrode running model or its lifetime")
			}
			body = `{"model":"c","done":true,"response":"{\"priority\":[\"release-check\",\"dependency-lock\",\"artifact-signing\"]}"}`
		default:
			t.Fatal(r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	var out strings.Builder
	sel, err := choose(terminal{bufio.NewReader(strings.NewReader("\ny\n\ny\n")), &out}, d)
	if err != nil || sel.Model != "c" || !strings.Contains(out.String(), "Already running: c") || strings.Contains(out.String(), "p. Download") || !slices.Equal(calls, []string{"/api/version", "/api/tags", "/api/ps", "/api/showa", "/api/showb", "/api/showc", "/api/showc"}) {
		t.Fatal(err, calls, out.String())
	}
	if _, err := sel.Explain(t.Context(), []byte(sample)); err != nil || calls[len(calls)-1] != "/api/generatec" {
		t.Fatal(err, calls)
	}
	t.Log(out.String())
}

func TestLargeModelMenu(t *testing.T) {
	names := []string{defaultModel, "zz-running"}
	for i := range 50 {
		names = append(names, fmt.Sprintf("a%02d", i))
	}
	slices.Sort(names)
	menu := menuModels(names, "zz-running")
	if len(menu) != 40 || !slices.Contains(menu, "zz-running") || !slices.Contains(menu, defaultModel) {
		t.Fatal(menu)
	}
}
