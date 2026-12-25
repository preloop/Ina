package advisor

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

const gb = 1e9

func TestFitLayers(t *testing.T) {
	model := publishedVariants[0]
	for _, tc := range []struct {
		name       string
		h          hardwareInfo
		could, now fitLevel
		text       string
	}{
		{"48 GiB GPU", hardwareInfo{gpu: "x", vram: 48 << 30, available: 47 << 30, known: true, memory: 64 << 30, memoryFree: 50 << 30}, fitGPU, fitGPU, "fits on the GPU"},
		{"24 GiB GPU", hardwareInfo{gpu: "x", vram: 24 << 30, available: 23 << 30, known: true, memory: 94 << 30, memoryFree: 60 << 30}, fitPartial, fitPartial, "partial offload, about 64%"},
		{"24 GiB GPU in use", hardwareInfo{gpu: "x", vram: 24 << 30, available: 1 << 30, known: true, memory: 94 << 30, memoryFree: 22 << 30}, fitPartial, fitNone, "partial offload"},
		{"24 GiB GPU, free memory unknown", hardwareInfo{gpu: "x", vram: 24 << 30, memory: 94 << 30, memoryFree: 60 << 30}, fitPartial, fitUnknown, "partial offload"},
		{"no GPU", hardwareInfo{memory: 64 << 30, memoryFree: 50 << 30}, fitCPU, fitCPU, "CPU only"},
		{"small machine", hardwareInfo{memory: 16 << 30, memoryFree: 8 << 30}, fitNone, fitNone, "will not fit, about"},
		{"GPU of unknown size", hardwareInfo{gpu: "PCI vendor 0x8086", memory: 16 << 30, memoryFree: 8 << 30}, fitUnknown, fitUnknown, "whose memory could not be read"},
		{"nothing known", hardwareInfo{}, fitUnknown, fitUnknown, "unknown: system memory"},
		{"Apple 64 GiB", hardwareInfo{unified: 64 << 30, memory: 64 << 30, available: 45 << 30, known: true}, fitGPU, fitGPU, "fits on the GPU"},
		{"Apple 48 GiB", hardwareInfo{unified: 48 << 30, memory: 48 << 30, available: 20 << 30, known: true}, fitPartial, fitNone, "partial offload"},
	} {
		could, now := tc.h.fits(model)
		if could.level != tc.could || now.level != tc.now || !strings.Contains(could.text, tc.text) {
			t.Errorf("%s: %+v, now %+v", tc.name, could, now)
		}
	}
	if fit, _ := (hardwareInfo{gpu: "x", vram: 48 << 30, memory: 64 << 30}).fits(publishedVariants[1]); fit.level != fitUnknown || !strings.Contains(fit.text, "Apple silicon") {
		t.Errorf("an Apple build was rated on another platform: %+v", fit)
	}
}

func TestRecommendation(t *testing.T) {
	small := variant{"35b-a3b-small", "Q2", 15 * gb, false}
	gpu := hardwareInfo{gpu: "x", vram: 24 << 30, available: 23 << 30, known: true, memory: 94 << 30, memoryFree: 60 << 30}
	if best, ok := gpu.recommend(publishedVariants); !ok || best.model() != defaultModel {
		t.Fatalf("24 GiB: %+v", best)
	}
	// A variant that fits on the GPU wins over a larger one that does not.
	if best, ok := gpu.recommend(append(slices.Clone(publishedVariants), small)); !ok || best != small {
		t.Fatalf("24 GiB with a small build: %+v", best)
	}
	if _, ok := (hardwareInfo{memory: 8 << 30, memoryFree: 4 << 30}).recommend(publishedVariants); ok {
		t.Fatal("recommended a variant that does not fit")
	}
	report := capacityReport(hardwareInfo{memory: 8 << 30, memoryFree: 4 << 30}, diskInfo{path: "/m", free: 10 * gb, known: true}, publishedVariants, "test")
	for _, want := range []string{"will not fit, about", "Not enough disk: 10.0 GB free of 37.0 GB needed", "Recommended: none", "never block a choice"} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
	}
}

func TestLinuxMemory(t *testing.T) {
	total, free := linuxMemory([]byte("MemTotal:       98837280 kB\nMemFree: 1 kB\nMemAvailable:   23451920 kB\n"))
	if total != 98837280<<10 || free != 23451920<<10 {
		t.Fatal(total, free)
	}
	if total, free := linuxMemory([]byte("MemTotal: x kB\nMemAvailable: 5 kB\n")); total != 0 || free != 0 {
		t.Fatal("accepted invalid counters")
	}
	if d := firstDisk([]string{"relative", "/does/not/exist", t.TempDir()}); !d.known || d.free == 0 {
		t.Fatalf("disk = %+v", d)
	}
}

func TestLookupVariants(t *testing.T) {
	var asked []string
	client := &http.Client{Transport: fakeTransport(func(r *http.Request) (*http.Response, error) {
		asked = append(asked, r.URL.Host+r.URL.Path)
		if r.Method != http.MethodGet || r.Body != nil || r.URL.RawQuery != "" {
			t.Fatal("the lookup sent more than a name")
		}
		body := ""
		switch r.URL.Path {
		case "/library/qwen4/tags":
			body = `<a href="/library/qwen4:35b-a3b"><a href="/library/qwen4:35b-a3b-q3_K_M"><a href="/library/qwen4:35b-a3b-q4_K_M"><a href="/library/qwen4:other">`
		case "/v2/library/qwen4/manifests/35b-a3b", "/v2/library/qwen4/manifests/35b-a3b-q4_K_M":
			body = `{"runner":"llamacpp","config":{"digest":"sha256:a"},"layers":[{"size":36000000000},{"size":900000000}]}`
		case "/v2/library/qwen4/manifests/35b-a3b-q3_K_M":
			body = `{"runner":"llamacpp","config":{"digest":"sha256:b"},"layers":[{"size":29000000000}]}`
		case "/v2/library/qwen4/manifests/35b-a3b-nvfp4":
			body = `{"runner":"mlx","config":{"digest":"sha256:c"},"layers":[{"size":35000000000}]}`
		default:
			return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	got, err := lookupVariants(t.Context(), client)
	want := []variant{{"35b-a3b", "Q4_K_M", 36.9 * gb, false}, {"35b-a3b-nvfp4", "nvfp4", 35 * gb, true}, {"35b-a3b-q3_K_M", "q3_K_M", 29 * gb, false}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("%+v, %v (%v)", got, err, asked)
	}
	down := &http.Client{Transport: fakeTransport(func(*http.Request) (*http.Response, error) { return nil, errors.New("offline") })}
	if _, err := lookupVariants(t.Context(), down); err == nil {
		t.Fatal("an unreachable registry gave variants")
	}
}

// remoteOllama is a server without the default model until it is pulled.
func remoteOllama(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()
	var calls []string
	pulled := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Path)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/api/version":
			io.WriteString(w, `{"version":"1"}`)
		case "/api/tags":
			io.WriteString(w, `{"models":[]}`)
		case "/api/ps":
			io.WriteString(w, `{"models":[{"name":"other:1b","size":4294967296,"size_vram":4294967296}]}`)
		case "/api/pull":
			pulled, _ = body["model"].(string)
			io.WriteString(w, `{"status":"pulling","digest":"a","total":900000000,"completed":900000000}`+"\n"+`{"status":"pulling","digest":"b","total":36000000000,"completed":18000000000}`+"\n"+`{"status":"success"}`+"\n")
		case "/api/show":
			if body["model"] != pulled {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			io.WriteString(w, `{"capabilities":["completion"],"model_info":{"general.architecture":"x"}}`)
		}
	}))
	t.Cleanup(server.Close)
	return server, &calls
}

type script struct {
	said    strings.Builder
	answers []string
	always  []string
}

func (s *script) ask(prompt string) (string, error) {
	s.said.WriteString(prompt + "\n")
	if len(s.answers) == 0 {
		return "", io.EOF
	}
	answer := s.answers[0]
	s.answers = s.answers[1:]
	return answer, nil
}

func (s *script) confirm(prompt string) (bool, error) {
	s.always = append(s.always, prompt)
	answer, err := s.ask(prompt)
	return answer == "y", err
}

func emptyHost(installed bool) discovery {
	return discovery{
		installed: func(string) bool { return installed }, client: ollamaClient(),
		remote: func(bool) *http.Client { return ollamaClient() },
		hardware: func() hardwareInfo {
			return hardwareInfo{os: "linux", arch: "amd64", memory: 64 << 30, memoryFree: 50 << 30}
		},
		disk:    func() diskInfo { return diskInfo{path: "/models", free: 200 * gb, known: true} },
		scan:    func(context.Context) serverScan { return serverScan{ports: []string{"11434 (Ollama)"}} },
		lookup:  func(context.Context) ([]variant, error) { return nil, errors.New("offline") },
		install: func(context.Context) error { return errors.New("not in tests") },
	}
}

func (s *script) request() LocalRequest {
	return LocalRequest{Confirm: yes, Always: s.confirm, Ask: s.ask, Say: func(text string) { s.said.WriteString(text) }}
}

func TestNothingFoundLeadsToARemotePull(t *testing.T) {
	server, calls := remoteOllama(t)
	s := &script{answers: []string{"n", "http://203.0.113.4", server.URL, "y", "p", "y", "y"}}
	r := s.request()
	r.Menu = true
	model, _, err := openLocalModel(t.Context(), r, emptyHost(false))
	if err != nil {
		t.Fatalf("%v\n%s", err, s.said.String())
	}
	// A loopback address given as a remote server may be a tunnel.
	if info := model.Info(); info.Name != defaultModel || !info.LAN || info.Endpoint != server.URL {
		t.Fatalf("info = %+v", info)
	}
	for _, want := range []string{
		"Found: no model server on this machine", "CPU only, slow", "built-in table of " + variantsDate, installerCommand,
		"or install to set up Ollama on this computer", "Not connected: plain HTTP is allowed only",
		"receives source excerpts over plain HTTP. Use only a server you trust on a private network.",
		"because the lookup failed", "Fit: unknown. The Ollama API does not report", "holds 4.0 GiB of models in GPU memory now",
		"Pull " + defaultModel + " (Q4_K_M, 37.0 GB) through Ollama at " + server.URL, "whose free disk is unknown", "Waiting for the model download: 18.9 GB of 37.0 GB\n",
	} {
		if !strings.Contains(s.said.String(), want) {
			t.Errorf("transcript lacks %q:\n%s", want, s.said.String())
		}
	}
	if !slices.Contains(*calls, "/api/pull") || slices.Contains(*calls, "/api/generate") {
		t.Fatalf("calls = %v", *calls)
	}
}

func TestNothingIsDownloadedOrInstalledByDefault(t *testing.T) {
	server, calls := remoteOllama(t)
	installs := 0
	host := emptyHost(false)
	host.install = func(context.Context) error { installs++; return errors.New("failed") }

	// Every answer left blank.
	s := &script{answers: []string{"", ""}}
	if _, _, err := openLocalModel(t.Context(), s.request(), host); !errors.Is(err, errNoServer) {
		t.Fatal(err)
	}
	// No pull command for a model that will not fit.
	for memory, want := range map[uint64]bool{64 << 30: true, 8 << 30: false} {
		small := emptyHost(false)
		small.hardware = func() hardwareInfo { return hardwareInfo{memory: memory, memoryFree: memory / 2} }
		s = &script{answers: []string{"", ""}}
		_, _, _ = openLocalModel(t.Context(), s.request(), small)
		if strings.Contains(s.said.String(), "Then: ollama pull") != want {
			t.Fatalf("%d bytes of memory: %s", memory, s.said.String())
		}
	}
	// Asking to install still needs its own yes, and a failure goes back.
	s = &script{answers: []string{"", "install", "", "install", "y", ""}}
	if _, _, err := openLocalModel(t.Context(), s.request(), host); !errors.Is(err, errNoServer) || installs != 1 {
		t.Fatalf("%v, %d installs", err, installs)
	}
	if !strings.Contains(s.said.String(), "Not connected: installation declined") || !strings.Contains(s.said.String(), "the installer did not finish") {
		t.Fatal(s.said.String())
	}
	// With Ollama present but stopped, Ina says so and offers no installation.
	s = &script{answers: []string{"", "install", ""}}
	if _, _, err := openLocalModel(t.Context(), s.request(), emptyHost(true)); !errors.Is(err, errNoServer) ||
		!strings.Contains(s.said.String(), "Ollama is installed, but no server answered") || strings.Contains(s.said.String(), "or install to set up") {
		t.Fatal(err, s.said.String())
	}
	// The default answer to the download question is no.
	s = &script{answers: []string{"", ""}}
	r := s.request()
	r.Endpoint, r.Model = server.URL, defaultModel
	if _, _, err := openLocalModel(t.Context(), r, host); err == nil || slices.Contains(*calls, "/api/pull") {
		t.Fatalf("%v, calls %v", err, *calls)
	}
	// Nobody to ask: no question, no lookup, no download.
	quiet := &script{}
	r = quiet.request()
	r.Ask = nil
	if _, _, err := openLocalModel(t.Context(), r, host); !errors.Is(err, errNoServer) || len(quiet.always) != 0 {
		t.Fatalf("%v, asked %v", err, quiet.always)
	}
	r.Endpoint, r.Model = server.URL, defaultModel
	if _, _, err := openLocalModel(t.Context(), r, host); !errors.Is(err, ErrNoLocalModel) || len(quiet.always) != 0 || slices.Contains(*calls, "/api/pull") {
		t.Fatalf("%v, asked %v", err, quiet.always)
	}
}

func TestMenuAcrossServers(t *testing.T) {
	ollama, _ := fakeOllama(t, "", nil)
	llama, _ := fakeOpenAI(t, llamaModels, "", nil)
	host := emptyHost(true)
	host.scan = func(ctx context.Context) serverScan {
		var s serverScan
		for _, base := range []string{ollama.URL, llama.URL} {
			c, err := connectTo(ctx, ollamaClient(), base, "")
			if err != nil {
				t.Fatal(err)
			}
			s.servers = append(s.servers, c)
		}
		return s
	}
	// The loaded model is the default, and other servers stay selectable.
	for answer, want := range map[string]string{"": "Example-35B-Q4.gguf", "2": "mid:14b"} {
		s := &script{answers: []string{answer}}
		r := s.request()
		r.Menu = true
		model, _, err := openLocalModel(t.Context(), r, host)
		if err != nil || model.Info().Name != want || !strings.Contains(s.said.String(), "Choose a model [4]") ||
			!strings.Contains(s.said.String(), "p. Check capacity for "+defaultModel) {
			t.Fatalf("%q: %v\n%s", answer, err, s.said.String())
		}
	}
	// Without a person, the loaded model is used, on whichever server it is.
	model, _, err := openLocalModel(t.Context(), LocalRequest{Confirm: yes}, host)
	if err != nil || model.Info().Endpoint != llama.URL {
		t.Fatal(err)
	}
	if _, _, err := openLocalModel(t.Context(), LocalRequest{Confirm: func(string) (bool, error) { return false, nil }}, discovery{}); err == nil {
		t.Fatal("scanned without consent")
	}
}

func TestRankingThroughAnOpenAIServer(t *testing.T) {
	content := `{\"priority\":[\"release-check\",\"dependency-lock\",\"artifact-signing\"]}`
	server, last := fakeOpenAI(t, llamaModels, "", func(map[string]any) (int, string) {
		return 200, `{"choices":[{"finish_reason":"stop","message":{"content":"` + content + `"}}]}`
	})
	d, _ := mockDiscovery(t, nil)
	d.client = ollamaClient()
	d.scan = func(ctx context.Context) serverScan {
		c, err := connectTo(ctx, d.client, server.URL, "")
		if err != nil {
			t.Fatal(err)
		}
		return serverScan{servers: []connection{c}}
	}
	s := &script{}
	in := &transcriptInput{lines: []string{"2\n", "y\n", "\n", "y\n", "y\n"}, out: &s.said}
	sel, err := choose(terminal{bufio.NewReader(in), &s.said}, d)
	if err != nil || sel.Harness != "local" || sel.Model != "Example-35B-Q4.gguf" {
		t.Fatalf("%+v, %v\n%s", sel, err, s.said.String())
	}
	got, err := sel.Explain(t.Context(), []byte(sample))
	if err != nil || !strings.Contains(got, "1. Address the reported gap in release-check") {
		t.Fatalf("%q, %v", got, err)
	}
	if prompt, _ := json.Marshal((*last)["messages"]); strings.Contains(string(prompt), "someone") {
		t.Fatal("the prompt holds a local path")
	}
	content = `{\"priority\":[\"invented\"]}`
	if _, err := sel.Explain(t.Context(), []byte(sample)); err == nil {
		t.Fatal("an invented ID was accepted")
	}
}
