package advisor

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

// variant is one published build of the default model.
type variant struct {
	tag   string
	quant string
	bytes uint64
	// mlx marks builds for Apple's runtime. Ina considers them on Apple
	// silicon only.
	mlx bool
}

func (v variant) model() string { return defaultRepository + ":" + v.tag }

const (
	defaultRepository = "qwen4"
	defaultFamily     = "35b-a3b"

	registryURL = "https://registry.ollama.ai/v2/library/"
	libraryURL  = "https://ollama.com/library/"
	// variantsDate is when publishedVariants was read from the registry.
	variantsDate = "2026-12-25"
)

// publishedVariants is the fallback when the registry is not asked. Sizes are
// the sums of the layers in each manifest. Aliases of the same build
// (35b-a3b-q4_K_M, 35b-a3b-bf16) are left out.
var publishedVariants = []variant{
	{"35b-a3b", "Q4_K_M", 36981025185, false},
	{"35b-a3b-nvfp4", "nvfp4", 35891786424, true},
	{"35b-a3b-dflash2-nvfp4", "dflash2-nvfp4", 36682127319, true},
	{"35b-a3b-gguf-bf16", "bf16", 113713821153, false},
	{"35b-a3b-mlx-bf16", "mlx-bf16", 113660050734, true},
}

type fitLevel int

const (
	fitUnknown fitLevel = iota
	fitNone
	fitCPU
	fitPartial
	fitGPU
)

// fit is an estimate with its reason. It never blocks a choice.
type fit struct {
	level fitLevel
	text  string
}

// requirement estimates the memory for weights, an 8K context and the
// runtime: the download size plus 8%, at least 1.5 GiB more.
func requirement(bytes uint64) uint64 { return bytes + max(bytes/100*8, 3<<29) }

func gib(bytes uint64) string { return fmt.Sprintf("%.1f GiB", float64(bytes)/(1<<30)) }

// Downloads are quoted in decimal units, like the registry does.
func gigabytes(bytes uint64) string { return fmt.Sprintf("%.1f GB", float64(bytes)/1e9) }

func assess(need, gpu, system uint64) fit {
	switch {
	case gpu >= need:
		return fit{fitGPU, "fits on the GPU"}
	case gpu+system < need:
		return fit{fitNone, fmt.Sprintf("will not fit, about %s short", gib(need-gpu-system))}
	case gpu == 0:
		return fit{fitCPU, "CPU only, slow"}
	}
	return fit{fitPartial, fmt.Sprintf("partial offload, about %d%% on the GPU and the rest in system memory", gpu*100/need)}
}

// budgets returns the memory a model could use on this machine: GPU and
// system, once with everything else stopped and once as things are now.
// Zero for both parts means unknown.
func (h hardwareInfo) budgets() (gpu, system, gpuNow, systemNow uint64) {
	reserve := max(h.memory/20, 2<<30)
	if h.unified > 0 {
		// macOS lets the GPU use about three quarters of unified memory.
		gpu = h.unified / 4 * 3
		system = h.unified - gpu - min(reserve, h.unified-gpu)
		if h.known {
			gpuNow = min(gpu, h.available)
			systemNow = min(system, h.available-gpuNow)
		}
		return gpu, system, gpuNow, systemNow
	}
	gpu, system = h.vram, h.memory-min(reserve, h.memory)
	if h.known {
		gpuNow = h.available
	}
	return gpu, system, gpuNow, h.memoryFree
}

// fits rates one variant twice: on this machine, and beside what runs now.
func (h hardwareInfo) fits(v variant) (could, now fit) {
	if v.mlx && h.unified == 0 {
		// Written for another platform. That is not a statement about memory.
		unsupported := fit{fitUnknown, "not rated: this build is for Apple silicon"}
		return unsupported, unsupported
	}
	if h.memory == 0 && h.unified == 0 {
		if h.vram > 0 && h.vram >= requirement(v.bytes) {
			return fit{fitGPU, "fits on the GPU"}, fit{fitUnknown, "unknown: free memory could not be read"}
		}
		unknown := fit{fitUnknown, "unknown: system memory could not be read"}
		return unknown, unknown
	}
	need := requirement(v.bytes)
	gpu, system, gpuNow, systemNow := h.budgets()
	could, now = assess(need, gpu, system), assess(need, gpuNow, systemNow)
	switch {
	case could.level < fitGPU && h.gpu != "" && gpu == 0:
		// A lower bound: a GPU is present, but its memory is not known.
		could.text = "unknown on the GPU, whose memory could not be read. Without it: " + could.text
		if could.level == fitNone {
			could.level = fitUnknown
		}
		now = fit{fitUnknown, "unknown: GPU memory could not be read"}
	case gpuNow == 0 && systemNow == 0 || gpu > 0 && !h.known:
		now = fit{fitUnknown, "unknown: free memory could not be read"}
	}
	return could, now
}

// recommend picks the variant that fits best. Between equal ratings the
// default build wins, then the smaller one.
func (h hardwareInfo) recommend(variants []variant) (variant, bool) {
	rated := slices.Clone(variants)
	slices.SortStableFunc(rated, func(a, b variant) int {
		aFit, _ := h.fits(a)
		bFit, _ := h.fits(b)
		return cmp.Or(cmp.Compare(bFit.level, aFit.level), cmp.Compare(isDefault(b), isDefault(a)), cmp.Compare(a.bytes, b.bytes))
	})
	if len(rated) == 0 {
		return variant{}, false
	}
	best, _ := h.fits(rated[0])
	return rated[0], best.level > fitNone
}

func isDefault(v variant) int {
	if v.model() == defaultModel {
		return 1
	}
	return 0
}

// diskInfo is the free space where Ollama would store a download.
type diskInfo struct {
	path  string
	free  uint64
	known bool
}

func modelDisk() diskInfo {
	home, _ := os.UserHomeDir()
	candidates := []string{os.Getenv("OLLAMA_MODELS"), "/usr/share/ollama/.ollama/models", "/var/lib/ollama"}
	if home != "" {
		candidates = append(candidates, filepath.Join(home, ".ollama", "models"), home)
	}
	return firstDisk(candidates)
}

func firstDisk(candidates []string) diskInfo {
	for _, path := range candidates {
		var stat syscall.Statfs_t
		if filepath.IsAbs(path) && syscall.Statfs(path, &stat) == nil {
			return diskInfo{path: path, free: uint64(stat.Bavail) * uint64(stat.Bsize), known: true}
		}
	}
	return diskInfo{}
}

func (d diskInfo) rate(bytes uint64) string {
	switch {
	case !d.known:
		return "Disk space unknown"
	case d.free < bytes:
		return fmt.Sprintf("Not enough disk: %s free of %s needed", gigabytes(d.free), gigabytes(bytes))
	}
	return "Enough disk"
}

// capacityReport explains, per variant, what this machine can do with it.
func capacityReport(h hardwareInfo, disk diskInfo, variants []variant, source string) string {
	var out strings.Builder
	fmt.Fprintf(&out, "Capacity of this machine for %s (estimates that never block a choice)\n", defaultModel)
	fmt.Fprintf(&out, "  Hardware: %s\n", h)
	switch {
	case h.unified > 0:
	case h.memory == 0:
		fmt.Fprintln(&out, "  System memory: unknown")
	case h.memoryFree == 0:
		fmt.Fprintf(&out, "  System memory: %s, availability unknown\n", gib(h.memory))
	default:
		fmt.Fprintf(&out, "  System memory: %s available / %s total\n", gib(h.memoryFree), gib(h.memory))
	}
	if disk.known {
		fmt.Fprintf(&out, "  Disk: %s free at %q\n", gigabytes(disk.free), disk.path)
	} else {
		fmt.Fprintln(&out, "  Disk: free space unknown")
	}
	fmt.Fprintf(&out, "  Published variants (%s):\n", source)
	for _, v := range variants {
		could, now := h.fits(v)
		fmt.Fprintf(&out, "  - %s (%s, %s): %s", v.tag, v.quant, gigabytes(v.bytes), could.text)
		if now.text != could.text {
			fmt.Fprintf(&out, ". With the memory free now: %s", now.text)
		}
		if could.level != fitUnknown || !v.mlx {
			fmt.Fprintf(&out, ". %s", disk.rate(v.bytes))
		}
		fmt.Fprintln(&out, ".")
	}
	if best, ok := h.recommend(variants); ok {
		could, _ := h.fits(best)
		fmt.Fprintf(&out, "  Recommended: %s (%s): %s.\n", best.model(), best.quant, could.text)
	} else {
		fmt.Fprintln(&out, "  Recommended: none of these variants on this machine. Use a remote model server or a smaller model you choose yourself.")
	}
	fmt.Fprintln(&out, "  Basis: download size plus 8% for the context and the runtime. Memory of several GPUs is not added up. Only a real load shows the result.")
	return out.String()
}

var (
	tagLink  = regexp.MustCompile(`/library/` + defaultRepository + `:(` + regexp.QuoteMeta(defaultFamily) + `[a-zA-Z0-9._-]{0,40})"`)
	quantTag = regexp.MustCompile(`^-?(gguf-)?`)
)

// lookupVariants reads the current variants and sizes from the Ollama
// registry. Its requests contain only the name of the public model.
func lookupVariants(ctx context.Context, client *http.Client) ([]variant, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	tags := []string{defaultFamily}
	for _, v := range publishedVariants {
		tags = append(tags, v.tag)
	}
	if page, err := fetch(ctx, client, libraryURL+defaultRepository+"/tags"); err == nil {
		for _, match := range tagLink.FindAllStringSubmatch(string(page), -1) {
			tags = append(tags, match[1])
		}
	}
	var seen []string
	var variants []variant
	builds := map[string]bool{}
	for _, tag := range tags {
		if slices.Contains(seen, tag) || len(seen) >= 24 {
			continue
		}
		seen = append(seen, tag)
		var manifest struct {
			Runner string `json:"runner"`
			Config struct {
				Digest string `json:"digest"`
			} `json:"config"`
			Layers []struct {
				Size uint64 `json:"size"`
			} `json:"layers"`
		}
		err := call(ctx, client, "The model registry", 10*time.Second, 4<<20, http.MethodGet, registryURL+defaultRepository+"/manifests/"+tag, nil, &manifest)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		var size uint64
		for _, layer := range manifest.Layers {
			size += min(layer.Size, 1<<44)
		}
		if size < 1<<20 || builds[manifest.Config.Digest] {
			continue
		}
		builds[manifest.Config.Digest] = true
		quant := quantTag.ReplaceAllString(strings.TrimPrefix(tag, defaultFamily), "")
		if quant == "" {
			quant = "Q4_K_M"
		}
		variants = append(variants, variant{tag: tag, quant: quant, bytes: size, mlx: manifest.Runner == "mlx"})
	}
	if len(variants) == 0 {
		return nil, errors.New("the model registry gave no usable answer")
	}
	return variants, nil
}

func fetch(ctx context.Context, client *http.Client, address string) ([]byte, error) {
	res, err := send(ctx, client, "The model library", http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	return io.ReadAll(io.LimitReader(res.Body, 4<<20))
}

func registryClient() *http.Client {
	client := remoteClient(true)
	client.Transport.(*http.Transport).DisableKeepAlives = false
	return client
}

// loadedModel is what Ollama reports about a model in memory.
type loadedModel struct {
	bytes, gpu uint64
}

func (s ollamaServer) loaded(ctx context.Context) map[string]loadedModel {
	var response struct {
		Models []struct {
			Name string `json:"name"`
			Size uint64 `json:"size"`
			VRAM uint64 `json:"size_vram"`
		} `json:"models"`
	}
	loaded := map[string]loadedModel{}
	if s.request(ctx, 5*time.Second, http.MethodGet, "/api/ps", nil, &response) == nil {
		for _, m := range response.Models {
			if safeModel(m.Name) && m.Size > 0 && m.Size < 1<<50 && m.VRAM <= m.Size {
				loaded[m.Name] = loadedModel{m.Size, m.VRAM}
			}
		}
	}
	return loaded
}

func (m loadedModel) placement() string {
	switch m.gpu {
	case 0:
		return gib(m.bytes) + " in memory, CPU only"
	case m.bytes:
		return gib(m.bytes) + " in memory, all on the GPU"
	}
	return fmt.Sprintf("%s in memory, partial offload with %d%% on the GPU", gib(m.bytes), m.gpu*100/m.bytes)
}

// remoteCapacity says what a remote Ollama reveals about its machine. Its API
// has no field for total memory or disk, so the fit stays unknown.
func remoteCapacity(loaded map[string]loadedModel, variants []variant, source string) string {
	var out strings.Builder
	fmt.Fprintf(&out, "Capacity of the remote server for %s\n", defaultModel)
	fmt.Fprintln(&out, "  Fit: unknown. The Ollama API does not report the memory, GPU or free disk of its machine.")
	var gpu uint64
	for _, m := range loaded {
		gpu += m.gpu
	}
	if gpu > 0 {
		fmt.Fprintf(&out, "  It holds %s of models in GPU memory now, so the GPU has at least that much.\n", gib(gpu))
	}
	fmt.Fprintf(&out, "  Published variants (%s):\n", source)
	for _, v := range variants {
		note := ""
		if v.mlx {
			note = ", for Apple silicon"
		}
		fmt.Fprintf(&out, "  - %s (%s, %s%s): needs about %s of GPU memory to run fully on the GPU, or that much GPU and system memory together.\n", v.tag, v.quant, gigabytes(v.bytes), note, gib(requirement(v.bytes)))
	}
	return out.String()
}
