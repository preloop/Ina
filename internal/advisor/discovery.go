package advisor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

func harnessInstalled(name string) bool {
	if _, err := exec.LookPath(name); err == nil {
		return true
	}
	if name == "ollama" && runtime.GOOS == "darwin" {
		info, err := os.Stat("/Applications/Ollama.app")
		return err == nil && info.IsDir()
	}
	return false
}

func cachedCodexModels() []string {
	dir := os.Getenv("CODEX_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		dir = filepath.Join(home, ".codex")
	}
	if !filepath.IsAbs(dir) {
		return nil
	}
	return readCodexModels(dir)
}

func readCodexModels(dir string) []string {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil
	}
	defer root.Close()
	const name, limit = "models_cache.json", 2 << 20
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil
	}
	file, err := root.Open(name)
	if err != nil {
		return nil
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || len(data) > limit {
		return nil
	}
	var cache struct {
		Models []struct {
			Slug       string `json:"slug"`
			Visibility string `json:"visibility"`
		} `json:"models"`
	}
	if json.Unmarshal(data, &cache) != nil {
		return nil
	}
	var models []string
	for _, model := range cache.Models {
		if model.Visibility == "list" && safeModel(model.Slug) {
			models = append(models, model.Slug)
		}
	}
	slices.Sort(models)
	models = slices.Compact(models)
	return models[:min(len(models), 24)]
}

type hardwareInfo struct {
	os        string
	arch      string
	gpu       string
	unified   uint64
	vram      uint64
	available uint64
	known     bool

	// System memory outside the GPU. On Apple silicon it is the same memory.
	memory     uint64
	memoryFree uint64
}

func (h hardwareInfo) total() uint64 {
	if h.unified != 0 {
		return h.unified
	}
	return h.vram
}

func (h hardwareInfo) String() string {
	var line strings.Builder
	fmt.Fprintf(&line, "%s/%s", h.os, h.arch)
	if h.gpu != "" {
		fmt.Fprintf(&line, ", GPU %s", h.gpu)
	} else {
		fmt.Fprint(&line, ", GPU undetected")
	}
	kind := "VRAM"
	if h.unified > 0 {
		kind = "unified RAM"
	}
	if h.total() == 0 {
		fmt.Fprint(&line, ", memory unknown")
	} else {
		available := "availability unknown"
		if h.known && h.available <= h.total() {
			available = fmt.Sprintf("%.1f GiB available", float64(h.available)/(1<<30))
			if h.unified > 0 {
				available = "~" + available
			}
		}
		fmt.Fprintf(&line, ", %s %s / %.1f GiB total", kind, available, float64(h.total())/(1<<30))
	}
	return line.String()
}

func describeHardware() hardwareInfo {
	h := hardwareInfo{os: runtime.GOOS, arch: runtime.GOARCH}
	switch runtime.GOOS {
	case "darwin":
		h.memory, _ = byteCount(systemOutput("/usr/sbin/sysctl", "-n", "hw.memsize"))
		h.memoryFree, _ = macAvailable(systemOutput("/usr/bin/vm_stat"), h.memory)
		if strings.TrimSpace(string(systemOutput("/usr/sbin/sysctl", "-n", "hw.optional.arm64"))) == "1" {
			h.unified, h.available = h.memory, h.memoryFree
			h.known = h.available > 0
			h.gpu = "Apple silicon"
		}
		display := systemOutput("/usr/sbin/system_profiler", "SPDisplaysDataType", "-json")
		gpu, vram := macGraphics(display)
		if gpu != "" {
			h.gpu, h.vram = gpu, vram
		}
	case "linux":
		data, _ := readBounded("/proc/meminfo", 64<<10)
		h.memory, h.memoryFree = linuxMemory(data)
		h.linuxGraphics("/sys/class/drm", systemOutput("/usr/bin/nvidia-smi", "--query-gpu=name,memory.total,memory.free", "--format=csv,noheader,nounits"))
	}
	return h
}

func linuxMemory(data []byte) (total, available uint64) {
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 3 || fields[2] != "kB" {
			continue
		}
		n, err := strconv.ParseUint(fields[1], 10, 50)
		switch {
		case err != nil:
		case fields[0] == "MemTotal:":
			total = n << 10
		case fields[0] == "MemAvailable:":
			available = n << 10
		}
	}
	return total, min(available, total)
}

func macGraphics(data []byte) (string, uint64) {
	var profile struct {
		Displays []struct {
			GPU  string `json:"sppci_model"`
			VRAM string `json:"spdisplays_vram"`
		} `json:"SPDisplaysDataType"`
	}
	if json.Unmarshal(data, &profile) != nil {
		return "", 0
	}
	var name string
	var largest uint64
	for _, display := range profile.Displays {
		gpu := hardwareLabel(display.GPU)
		vram := macVRAM(display.VRAM)
		if gpu != "" && (name == "" || vram > largest) {
			name, largest = gpu, vram
		}
	}
	return name, largest
}

func macVRAM(value string) uint64 {
	parts := strings.Fields(value)
	if len(parts) != 2 {
		return 0
	}
	n, err := strconv.ParseUint(parts[0], 10, 32)
	if err != nil {
		return 0
	}
	switch parts[1] {
	case "MB":
		return n << 20
	case "GB":
		return n << 30
	default:
		return 0
	}
}

func hardwareLabel(label string) string {
	if len(label) > 80 || strings.ContainsFunc(label, func(r rune) bool { return r < ' ' || r > '~' }) {
		return ""
	}
	return strings.TrimSpace(label)
}

func byteCount(data []byte) (uint64, bool) {
	n, err := strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// Estimate reclaimable unified memory from free and inactive pages. Speculative
// pages are already counted as free by Darwin.
func macAvailable(data []byte, total uint64) (uint64, bool) {
	header, body, ok := strings.Cut(string(data), "\n")
	var size uint64
	if !ok {
		return 0, false
	}
	if _, err := fmt.Sscanf(header, "Mach Virtual Memory Statistics: (page size of %d bytes)", &size); err != nil || (size != 4096 && size != 16384) {
		return 0, false
	}
	pages := make(map[string]uint64)
	for line := range strings.SplitSeq(body, "\n") {
		key, value, _ := strings.Cut(line, ":")
		if key != "Pages free" && key != "Pages inactive" {
			continue
		}
		count, valid := byteCount([]byte(strings.TrimSuffix(strings.TrimSpace(value), ".")))
		if _, duplicate := pages[key]; duplicate || !valid || count > total/size {
			return 0, false
		}
		pages[key] = count
	}
	sum := pages["Pages free"] + pages["Pages inactive"]
	if len(pages) != 2 || sum > total/size {
		return 0, false
	}
	return sum * size, true
}

// Compare single devices by available memory. Never pool memory across cards.
func (h *hardwareInfo) considerGPU(name string, total, available uint64, known bool) {
	known = known && total > 0 && available <= total
	if !known {
		available = 0
	}
	better := available > h.available || available == h.available && total > h.vram
	if h.gpu == "" || known && !h.known || known == h.known && better {
		h.gpu, h.vram, h.available, h.known = name, total, available, known
	}
}

func (h *hardwareInfo) linuxGraphics(root string, nvidia []byte) {
	for row := range strings.SplitSeq(string(nvidia), "\n") {
		cols := strings.Split(row, ",")
		if len(cols) != 3 {
			continue
		}
		name := hardwareLabel(cols[0])
		total, err := strconv.ParseUint(strings.TrimSpace(cols[1]), 10, 32)
		free, freeErr := strconv.ParseUint(strings.TrimSpace(cols[2]), 10, 32)
		if name != "" && err == nil {
			h.considerGPU(name, total<<20, free<<20, freeErr == nil)
		}
	}
	cards, _ := filepath.Glob(filepath.Join(root, "card*", "device"))
	for _, card := range cards {
		data, err := os.ReadFile(filepath.Join(card, "vendor"))
		if err != nil {
			continue
		}
		vendor := strings.TrimSpace(string(data))
		if len(vendor) != 6 || !strings.HasPrefix(vendor, "0x") {
			continue
		}
		if _, err := strconv.ParseUint(vendor[2:], 16, 16); err != nil {
			continue
		}
		data, err = os.ReadFile(filepath.Join(card, "mem_info_vram_total"))
		if err != nil {
			data = nil
		}
		total, _ := byteCount(data)
		data, err = os.ReadFile(filepath.Join(card, "mem_info_vram_used"))
		used, ok := byteCount(data)
		h.considerGPU("PCI vendor "+vendor, total, total-min(total, used), err == nil && ok && used <= total)
	}
}

// Run only fixed, system-owned hardware probes without the caller's directory or environment.
func systemOutput(path string, args ...string) []byte {
	return boundedOutput(context.Background(), time.Second, 256<<10, path, args...)
}

func boundedOutput(ctx context.Context, timeout time.Duration, limit int, path string, args ...string) []byte {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = "/"
	cmd.Env = []string{"LANG=C", "LC_ALL=C"}
	cmd.WaitDelay = 100 * time.Millisecond
	output := boundedBuffer{limit: limit}
	cmd.Stdout = &output
	err := cmd.Run()
	// lsof also exits with 1 when it could not read every process.
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1 && path == "/usr/sbin/lsof") {
		return nil
	}
	return output.buffer.Bytes()
}

type boundedBuffer struct {
	buffer bytes.Buffer
	limit  int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if b.buffer.Len()+len(p) > b.limit {
		return 0, errors.New("system probe output too large")
	}
	return b.buffer.Write(p)
}
