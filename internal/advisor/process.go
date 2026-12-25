package advisor

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// product is a model server Ina recognizes. Port is its documented default,
// or 0. Programs and modules identify its process. Proxies that forward to
// hosted models are left out on purpose.
type product struct {
	name     string
	port     uint16
	programs []string
	modules  []string
}

const (
	productOllama   = "Ollama"
	productLMStudio = "LM Studio"
	productLlama    = "llama.cpp server"
	productVLLM     = "vLLM"
	productSGLang   = "SGLang"
	productOther    = "OpenAI-compatible server"
)

var products = []product{
	{productOllama, 11434, []string{"ollama"}, nil},
	{productLMStudio, 1234, []string{"llmster", "lm-studio"}, nil},
	{productLlama, 8080, []string{"llama-server", "llamafile"}, []string{"llama_cpp.server"}},
	{productVLLM, 8000, []string{"vllm"}, []string{"vllm", "vllm.entrypoints.openai.api_server"}},
	{productSGLang, 30000, []string{"sglang"}, []string{"sglang", "sglang.launch_server"}},
	{"LocalAI", 8080, []string{"local-ai", "localai"}, nil},
	{"MLX LM", 8080, []string{"mlx_lm.server", "mlx_vlm.server"}, []string{"mlx_lm.server", "mlx_lm", "mlx_vlm.server"}},
	{"Text generation web UI", 5000, nil, nil},
	{"KoboldCpp", 5001, []string{"koboldcpp", "koboldcpp.py"}, nil},
	{"GPT4All", 4891, []string{"gpt4all"}, nil},
	{"Text Generation Inference", 0, []string{"text-generation-router"}, nil},
}

// matchProduct names the model server behind a command line. The arguments
// are only compared. They are never printed, because they can hold keys.
func matchProduct(args []string) string {
	if len(args) == 0 {
		return ""
	}
	if strings.Contains(strings.Join(args, " "), "/LM Studio.app/") {
		return productLMStudio
	}
	program, dir := filepath.Base(args[0]), filepath.Dir(args[0])
	// Ollama starts one private worker per loaded model.
	if program == "ollama" && len(args) > 1 && args[1] == "runner" ||
		program != "ollama" && (strings.HasSuffix(dir, "/lib/ollama") || strings.Contains(dir, "/Ollama.app/")) {
		return ""
	}
	names := []string{program}
	module := ""
	if strings.HasPrefix(strings.ToLower(program), "python") {
		names = nil
		for i, arg := range args[1:] {
			if arg == "-m" && i+2 < len(args) {
				module = args[i+2]
				break
			}
			if !strings.HasPrefix(arg, "-") {
				names = []string{filepath.Base(arg)}
				break
			}
		}
	}
	for _, p := range products {
		if slices.ContainsFunc(names, func(name string) bool { return slices.Contains(p.programs, name) }) ||
			module != "" && slices.Contains(p.modules, module) {
			return p.name
		}
	}
	return ""
}

// serverProcess is a known model server that is running, with the addresses
// it listens on. Hidden means the operating system did not show them.
type serverProcess struct {
	product string
	pid     int
	listen  []netip.AddrPort
	hidden  bool
}

type processScan struct {
	servers []serverProcess
	total   int
	err     string
}

// maxKnown bounds how many server processes and addresses are followed.
const maxKnown = 16

func readBounded(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, limit))
}

type socket struct {
	address netip.AddrPort
	uid     uint32
	inode   string
}

// linuxProcesses reads the process list, the listening sockets and the
// socket links the current user may see under root, normally /proc.
func linuxProcesses(ctx context.Context, root string) processScan {
	entries, err := os.ReadDir(root)
	if err != nil {
		return processScan{err: "the process list could not be read"}
	}
	var scan processScan
	var sockets []socket
	for _, name := range []string{"net/tcp", "net/tcp6"} {
		if data, err := readBounded(filepath.Join(root, name), 8<<20); err == nil {
			sockets = append(sockets, listeningSockets(data)...)
		}
	}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		if ctx.Err() != nil {
			scan.err = "the process scan stopped at its time limit"
			break
		}
		scan.total++
		dir := filepath.Join(root, entry.Name())
		data, err := readBounded(filepath.Join(dir, "cmdline"), 16<<10)
		if err != nil {
			continue
		}
		name := matchProduct(strings.Split(strings.TrimRight(string(data), "\x00"), "\x00"))
		if name == "" || len(scan.servers) >= maxKnown {
			continue
		}
		server := serverProcess{product: name, pid: pid}
		links, err := os.ReadDir(filepath.Join(dir, "fd"))
		if err == nil {
			held := map[string]bool{}
			for _, link := range links {
				if target, err := os.Readlink(filepath.Join(dir, "fd", link.Name())); err == nil {
					held[target] = true
				}
			}
			for _, s := range sockets {
				if held["socket:["+s.inode+"]"] {
					server.listen = append(server.listen, s.address)
				}
			}
		} else {
			// The links of another user's process are private, but the socket
			// table names the owner. A service account owns few sockets.
			server.hidden = true
			if info, err := os.Stat(dir); err == nil {
				if stat, ok := info.Sys().(*syscall.Stat_t); ok && stat.Uid != 0 {
					for _, s := range sockets {
						if s.uid == stat.Uid && len(server.listen) < 4 {
							server.listen = append(server.listen, s.address)
						}
					}
				}
			}
		}
		scan.servers = append(scan.servers, server)
	}
	return scan
}

// listeningSockets parses /proc/net/tcp or tcp6.
func listeningSockets(data []byte) []socket {
	var sockets []socket
	lines := bufio.NewScanner(bytes.NewReader(data))
	for lines.Scan() {
		fields := strings.Fields(lines.Text())
		if len(fields) < 10 || fields[3] != "0A" {
			continue
		}
		host, port, ok := strings.Cut(fields[1], ":")
		raw, err := hex.DecodeString(host)
		n, portErr := strconv.ParseUint(port, 16, 16)
		uid, uidErr := strconv.ParseUint(fields[7], 10, 32)
		if !ok || err != nil || portErr != nil || uidErr != nil || len(raw)%4 != 0 {
			continue
		}
		// The kernel prints each 32-bit word in host order.
		for i := 0; i < len(raw); i += 4 {
			binary.NativeEndian.PutUint32(raw[i:], binary.BigEndian.Uint32(raw[i:]))
		}
		if addr, ok := netip.AddrFromSlice(raw); ok {
			sockets = append(sockets, socket{netip.AddrPortFrom(addr.Unmap(), uint16(n)), uint32(uid), fields[9]})
		}
	}
	return sockets
}

// darwinProcesses combines the output of ps and lsof. Without elevated
// privileges lsof lists only the sockets of the current user.
func darwinProcesses(ps, lsof []byte) processScan {
	if len(ps) == 0 {
		return processScan{err: "the process list could not be read"}
	}
	listen := map[int][]netip.AddrPort{}
	pid := 0
	for line := range strings.SplitSeq(string(lsof), "\n") {
		switch {
		case strings.HasPrefix(line, "p"):
			pid, _ = strconv.Atoi(line[1:])
		case strings.HasPrefix(line, "n"):
			address := strings.Replace(line[1:], "*:", "0.0.0.0:", 1)
			if parsed, err := netip.ParseAddrPort(address); err == nil && pid > 0 && !slices.Contains(listen[pid], parsed) {
				listen[pid] = append(listen[pid], parsed)
			}
		}
	}
	var scan processScan
	for line := range strings.SplitSeq(string(ps), "\n") {
		id, command, ok := strings.Cut(strings.TrimSpace(line), " ")
		pid, err := strconv.Atoi(id)
		if !ok || err != nil {
			continue
		}
		scan.total++
		name := matchProduct(strings.Fields(command))
		if name == "" || len(scan.servers) >= maxKnown {
			continue
		}
		// LM Studio has many helper processes. Only the listening one counts.
		if name == productLMStudio && len(listen[pid]) == 0 {
			continue
		}
		scan.servers = append(scan.servers, serverProcess{product: name, pid: pid, listen: listen[pid], hidden: len(listen[pid]) == 0})
	}
	return scan
}

func localProcesses(ctx context.Context, goos string) processScan {
	switch goos {
	case "linux":
		return linuxProcesses(ctx, "/proc")
	case "darwin":
		const limit = 8 << 20
		return darwinProcesses(
			boundedOutput(ctx, 3*time.Second, limit, "/bin/ps", "-axww", "-o", "pid=,command="),
			boundedOutput(ctx, 3*time.Second, limit, "/usr/sbin/lsof", "-nP", "-iTCP", "-sTCP:LISTEN", "-F", "pn"),
		)
	}
	return processScan{err: "the process scan supports macOS and Linux only"}
}

// loopbackBase turns a listening address into a URL on this machine. A server
// that listens on one network address only is not contacted.
func loopbackBase(address netip.AddrPort) (string, bool) {
	ip := address.Addr()
	if ip.IsUnspecified() {
		ip = netip.AddrFrom4([4]byte{127, 0, 0, 1})
	}
	if !ip.IsLoopback() || address.Port() == 0 {
		return "", false
	}
	return "http://" + netip.AddrPortFrom(ip, address.Port()).String(), true
}
