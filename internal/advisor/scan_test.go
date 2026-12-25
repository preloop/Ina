package advisor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestMatchProduct(t *testing.T) {
	for command, want := range map[string]string{
		"/usr/local/bin/ollama serve":                                          productOllama,
		"/Applications/Ollama.app/Contents/Resources/ollama serve":             productOllama,
		"/usr/local/bin/ollama runner --port 40001":                            "",
		"/usr/local/lib/ollama/llama-server --port 40002":                      "",
		"/opt/llama.cpp/build/bin/llama-server -m /models/a.gguf --port 18090": productLlama,
		"/home/dev/ollama-notes/llama-server --port 1":                         productLlama,
		"/Applications/LM Studio.app/Contents/MacOS/LM Studio":                 productLMStudio,
		"/venv/bin/python3 /venv/bin/vllm serve Example/Model":                 productVLLM,
		"python3 -m vllm.entrypoints.openai.api_server --model x":              productVLLM,
		"/usr/bin/python3.12 -u -m sglang.launch_server --port 9":              productSGLang,
		"python -m mlx_lm.server":                                              "MLX LM",
		"python3 app.py --engine vllm":                                         "",
		"/usr/bin/vim ollama":                                                  "",
		"litellm --port 4000":                                                  "",
		"":                                                                     "",
	} {
		if got := matchProduct(strings.Fields(command)); got != want {
			t.Errorf("%q = %q, want %q", command, got, want)
		}
	}
}

// fakeProc builds a /proc tree. Every file belongs to the current user.
func fakeProc(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(path, text string) {
		t.Helper()
		path = filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	link := func(pid, fd, target string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(root, pid, "fd"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(root, pid, "fd", fd)); err != nil {
			t.Fatal(err)
		}
	}
	row := func(address, state string, uid, inode int) string {
		return fmt.Sprintf("   0: %s 00000000:0000 %s 00000000:00000000 00:00000000 00000000 %5d        0 %d 1 0 100 0 0 10 0\n", address, state, uid, inode)
	}
	header := "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"
	write("net/tcp", header+
		row("0100007F:46AA", "0A", 1, 501)+ // 127.0.0.1:18090
		row("0100007F:1F90", "01", 1, 502)+ // connected, not listening
		row("0101A8C0:2CAA", "0A", 1, 503)+ // 192.168.1.1:11434
		row("0100007F:1111", "0A", 1, 504)) // unrelated
	write("net/tcp6", header+
		row("00000000000000000000000000000000:2CAB", "0A", os.Getuid(), 505)+ // [::]:11435
		row("00000000000000000000000001000000:2CAC", "0A", 1, 506)) // [::1]:11436
	write("10/cmdline", "/opt/bin/llama-server\x00--api-key\x00synthetic-secret\x00")
	link("10", "3", "socket:[501]")
	link("10", "4", "socket:[502]")
	write("11/cmdline", "/usr/local/bin/ollama\x00serve\x00")
	link("11", "3", "socket:[503]")
	write("12/cmdline", "/usr/bin/editor\x00")
	link("12", "3", "socket:[504]")
	write("13/cmdline", "/usr/local/bin/ollama\x00serve\x00")
	link("13", "3", "socket:[506]")
	write("14/cmdline", "vllm\x00serve\x00")
	link("14", "3", "/dev/null")
	write("15/cmdline", "/usr/local/bin/ollama\x00serve\x00") // its links are private
	write("uptime", "1")
	return root
}

func TestLinuxProcesses(t *testing.T) {
	scan := linuxProcesses(t.Context(), fakeProc(t))
	got := map[int]string{}
	for _, s := range scan.servers {
		got[s.pid] = fmt.Sprint(s.product, " ", s.listen, " ", s.hidden)
	}
	own := "Ollama [[::]:11435] true"
	if os.Getuid() == 0 {
		own = "Ollama [] true" // the sockets of root are never guessed
	}
	want := map[int]string{
		10: "llama.cpp server [127.0.0.1:18090] false", 11: "Ollama [192.168.1.1:11434] false",
		13: "Ollama [[::1]:11436] false", 14: "vLLM [] false", 15: own,
	}
	if scan.total != 6 || scan.err != "" || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("total %d, %v\nwant %v", scan.total, got, want)
	}
	if scan := linuxProcesses(t.Context(), filepath.Join(t.TempDir(), "absent")); scan.err == "" {
		t.Fatal("an unreadable process list was not reported")
	}
}

func TestDarwinProcesses(t *testing.T) {
	ps := "  1 /sbin/launchd\n 20 /Applications/Ollama.app/Contents/Resources/ollama serve\n 21 /Applications/LM Studio.app/Contents/MacOS/LM Studio\n" +
		" 22 /Applications/LM Studio.app/Contents/Frameworks/Helper --type=utility\n 23 /opt/homebrew/bin/llama-server --api-key synthetic-secret\n"
	lsof := "p20\nf3\nn*:11500\nf4\nn*:11500\np22\nf9\nn127.0.0.1:1300\np99\nf1\nn[::1]:80\n"
	scan := darwinProcesses([]byte(ps), []byte(lsof))
	got := ""
	for _, s := range scan.servers {
		got += fmt.Sprintln(s.product, s.pid, s.listen, s.hidden)
	}
	want := "Ollama 20 [0.0.0.0:11500] false\nLM Studio 22 [127.0.0.1:1300] false\nllama.cpp server 23 [] true\n"
	if got != want || scan.total != 5 {
		t.Fatalf("%d\n%s", scan.total, got)
	}
	if darwinProcesses(nil, nil).err == "" {
		t.Fatal("an unreadable process list was not reported")
	}
}

func TestLoopbackBase(t *testing.T) {
	for address, want := range map[string]string{
		"0.0.0.0:11434": "http://127.0.0.1:11434", "[::]:8000": "http://127.0.0.1:8000", "[::1]:9": "http://[::1]:9",
		"127.0.0.2:80": "http://127.0.0.2:80", "192.168.1.4:11434": "", "203.0.113.4:11434": "", "127.0.0.1:0": "",
	} {
		if got, _ := loopbackBase(netip.MustParseAddrPort(address)); got != want {
			t.Errorf("%s = %q, want %q", address, got, want)
		}
	}
}

// fakeOpenAI is an OpenAI-compatible server. It records the last chat request.
func fakeOpenAI(t *testing.T, models, studio string, chat func(body map[string]any) (int, string)) (*httptest.Server, *map[string]any) {
	t.Helper()
	last := map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("a key was sent")
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/v1/models":
			io.WriteString(w, models)
		case r.Method == "GET" && r.URL.Path == "/api/v0/models" && studio != "":
			io.WriteString(w, studio)
		case r.Method == "POST" && r.URL.Path == "/v1/chat/completions" && chat != nil:
			body := map[string]any{}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			last = body
			code, answer := chat(body)
			w.WriteHeader(code)
			io.WriteString(w, answer)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return server, &last
}

func portOf(t *testing.T, address string) uint16 {
	t.Helper()
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.ParseUint(u.Port(), 10, 16)
	if err != nil {
		t.Fatal(err)
	}
	return uint16(n)
}

const llamaModels = `{"object":"list","data":[{"id":"/home/someone/models/Example-35B-Q4.gguf","owned_by":"llamacpp","meta":{"n_ctx":8192,"n_params":34700000000,"ftype":"Q4_K - Medium"}},{"id":"text-embedding-1"},{"id":"bad id"},{"id":"hosted-cloud"}]}`

func TestScanServers(t *testing.T) {
	ollama, _ := fakeOllama(t, "mid:14b", nil)
	llama, _ := fakeOpenAI(t, llamaModels, "", nil)
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "<html>") }))
	defer web.Close()
	locked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer locked.Close()
	local := func(address string) []netip.AddrPort {
		return []netip.AddrPort{netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), portOf(t, address))}
	}
	known := []product{{name: productOllama, port: portOf(t, ollama.URL)}, {name: productVLLM, port: portOf(t, web.URL)}, {name: "Portless"}}
	scan := scanServers(t.Context(), ollamaClient(), known, func(context.Context) processScan {
		return processScan{total: 40, servers: []serverProcess{
			{product: productOllama, pid: 5, listen: local(ollama.URL)},
			{product: productLlama, pid: 6, listen: local(llama.URL)},
			{product: productVLLM, pid: 7, listen: local(locked.URL)},
			{product: productOllama, pid: 8, listen: []netip.AddrPort{netip.MustParseAddrPort("192.168.1.1:11434")}},
			{product: productSGLang, pid: 9, hidden: true},
		}}
	})
	if len(scan.servers) != 2 || scan.servers[0].running != "mid:14b" || scan.servers[1].product != productLlama {
		t.Fatalf("servers = %+v", scan.servers)
	}
	report := scan.report()
	for _, want := range []string{
		fmt.Sprintf("%d (Ollama)", portOf(t, ollama.URL)), "40 running processes, 5 of a known model server",
		"(standard port, process 5), eligible models (3): embed:latest, mid:14b, small:7b. Loaded: mid:14b",
		"Found: llama.cpp server at " + llama.URL + " (process 6), eligible models (1)",
		"(process 7) answered, but The model server asked for credentials. Ina sends none.",
		"Ollama (process 8) listens on a network address only", "SGLang (process 9) runs, but no listening address is visible",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
	}
	if strings.Contains(report, web.URL) {
		t.Error("an unrelated program on a standard port was reported")
	}
}

func TestScanIsBounded(t *testing.T) {
	// A listener that never answers must not hold up the scan.
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	started := time.Now()
	scan := scanServers(ctx, ollamaClient(), []product{{name: productOllama, port: portOf(t, "http://"+silent.Addr().String())}},
		func(context.Context) processScan { return processScan{err: "not supported here"} })
	if time.Since(started) > 5*time.Second || !strings.Contains(scan.report(), "Not checked in full: not supported here") || !strings.Contains(scan.report(), "Found: no model server") {
		t.Fatalf("%s: %s", time.Since(started), scan.report())
	}
}

func TestOpenAICompatibleModel(t *testing.T) {
	answer := `{"model":"Example-35B-Q4.gguf","choices":[{"finish_reason":"stop","message":{"content":"{\"ok\":true}","reasoning_content":"hidden"}}],"usage":{"prompt_tokens":321,"completion_tokens":12}}`
	code := 200
	server, last := fakeOpenAI(t, llamaModels, "", func(map[string]any) (int, string) { return code, answer })
	model, installed, err := OpenLocalModel(t.Context(), LocalRequest{Endpoint: server.URL, Confirm: yes})
	if err != nil || !slices.Equal(installed, []string{"/home/someone/models/Example-35B-Q4.gguf"}) {
		t.Fatalf("%v, %v", installed, err)
	}
	info := model.Info()
	if info.Name != "Example-35B-Q4.gguf" || info.Server != productLlama || info.ContextLength != 8192 || info.Quantization != "Q4_K_M" ||
		info.ParameterSize != "34.7B" || !info.WasRunning || info.LAN {
		t.Fatalf("info = %+v", info)
	}
	g := Generation{System: "s", Prompt: "p", Schema: map[string]any{"type": "object"}, ContextTokens: 4096, MaxTokens: 256, Timeout: time.Second}
	result, err := model.Generate(t.Context(), g)
	if err != nil || result.Text != `{"ok":true}` || result.PromptTokens != 321 || result.OutputTokens != 12 || result.Truncated {
		t.Fatalf("result = %+v, %v", result, err)
	}
	body := *last
	if body["model"] != "/home/someone/models/Example-35B-Q4.gguf" || body["stream"] != false || body["max_tokens"] != float64(256) || body["tools"] != nil ||
		body["temperature"] != float64(0) || body["response_format"].(map[string]any)["type"] != "json_schema" ||
		body["chat_template_kwargs"].(map[string]any)["enable_thinking"] != false || len(body["messages"].([]any)) != 2 {
		t.Fatalf("request = %v", body)
	}
	answer = strings.Replace(answer, `"stop"`, `"length"`, 1)
	if result, err := model.Generate(t.Context(), g); err != nil || !result.Truncated {
		t.Fatalf("a cut answer was not marked: %+v, %v", result, err)
	}
	for _, bad := range []string{`{"model":"another","choices":[{"finish_reason":"stop"}]}`, `{"choices":[]}`, `{"choices":[{"message":{"content":"x"}}]}`, `private text`} {
		answer = bad
		if _, err := model.Generate(t.Context(), g); err == nil || strings.Contains(err.Error(), "private text") {
			t.Fatalf("%s: %v", bad, err)
		}
	}
	code = 500
	if _, err := model.Generate(t.Context(), g); err == nil {
		t.Fatal("a server error was accepted")
	}
	if model.Placement(t.Context()) != "" {
		t.Fatal("placement invented for a server that does not report it")
	}
}

func TestLMStudioLoadedState(t *testing.T) {
	server, _ := fakeOpenAI(t, `{"object":"list","data":[{"id":"maker/idle-7b"},{"id":"maker/busy-14b"}]}`,
		`{"data":[{"id":"maker/idle-7b","type":"llm","state":"not-loaded","quantization":"Q4_K_M","max_context_length":32768},
		{"id":"maker/busy-14b","type":"vlm","state":"loaded","quantization":"4bit","max_context_length":32768,"loaded_context_length":4096},
		{"id":"maker/vector","type":"embeddings","state":"loaded"}]}`, nil)
	model, _, err := OpenLocalModel(t.Context(), LocalRequest{Endpoint: server.URL, Confirm: yes})
	if err != nil {
		t.Fatal(err)
	}
	if info := model.Info(); info.Name != "busy-14b" || info.Server != productLMStudio || info.ContextLength != 4096 || !info.WasRunning {
		t.Fatalf("info = %+v", info)
	}
	// A short name selects the same model as the full ID.
	for _, name := range []string{"idle-7b", "maker/idle-7b"} {
		model, _, err := OpenLocalModel(t.Context(), LocalRequest{Endpoint: server.URL, Model: name, Confirm: yes})
		if err != nil || model.Info().Name != "idle-7b" || model.Info().WasRunning {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestThinkingIsTurnedOff(t *testing.T) {
	var sent map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			io.WriteString(w, `{"version":"1"}`)
		case "/api/tags":
			io.WriteString(w, `{"models":[{"name":"deep:1b"}]}`)
		case "/api/show":
			// More than other answers may hold: the tensor list is long.
			io.WriteString(w, `{"capabilities":["completion","thinking"],"model_info":{"general.architecture":"x"},"tensors":"`+strings.Repeat("x", 300<<10)+`"}`)
		case "/api/ps":
			io.WriteString(w, `{"models":[{"name":"deep:1b","size":4294967296,"size_vram":1073741824}]}`)
		case "/api/generate":
			_ = json.NewDecoder(r.Body).Decode(&sent)
			io.WriteString(w, `{"model":"deep:1b","done":true,"response":"{}"}`)
		}
	}))
	defer server.Close()
	model, _, err := OpenLocalModel(t.Context(), LocalRequest{Endpoint: server.URL, Model: "deep:1b", Confirm: yes})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := model.Generate(t.Context(), Generation{Prompt: "p", ContextTokens: 4096, MaxTokens: 10, Timeout: time.Second}); err != nil || sent["think"] != false {
		t.Fatalf("think = %v, %v", sent["think"], err)
	}
	if got := model.Placement(t.Context()); got != "4.0 GiB in memory, partial offload with 25% on the GPU" {
		t.Fatalf("placement = %q", got)
	}
}

func TestRemoteAddressIsCheckedWhenDialed(t *testing.T) {
	addresses := []netip.Addr{netip.MustParseAddr("169.254.169.254"), netip.MustParseAddr("203.0.113.5"), netip.MustParseAddr("10.0.0.5")}
	for _, tc := range []struct {
		encrypted bool
		addresses []netip.Addr
		want      string
	}{
		{false, addresses, "10.0.0.5"}, {true, addresses, "203.0.113.5"}, {false, addresses[:2], ""}, {true, addresses[:1], ""},
	} {
		dialed := ""
		_, err := dialAllowed(tc.addresses, tc.encrypted, func(ip netip.Addr) (net.Conn, error) { dialed = ip.String(); return nil, nil })
		if dialed != tc.want || (err != nil) != (tc.want == "") || err != nil && !errors.Is(err, errRemoteAddress) {
			t.Errorf("encrypted %t: dialed %q, %v; want %q", tc.encrypted, dialed, err, tc.want)
		}
	}
}

func TestPullReportsAnOldServer(t *testing.T) {
	for stream, want := range map[string]error{
		`{"status":"pulling manifest"}` + "\n" + `{"error":"412: private text requires a newer version of Ollama."}`: errOldOllama,
		`{"status":"pulling manifest"}`: nil,
		`not JSON`:                      nil,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, stream) }))
		err := ollamaServer{base: server.URL, client: ollamaClient()}.pull(t.Context(), defaultModel, func(uint64) {})
		server.Close()
		if err == nil || want != nil && !errors.Is(err, want) || bytes.Contains([]byte(err.Error()), []byte("private")) {
			t.Errorf("%s: %v", stream, err)
		}
	}
}
