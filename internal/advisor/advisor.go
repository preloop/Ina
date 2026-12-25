// Package advisor explains the results of Ina's control checks.
package advisor

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"sync"
)

const (
	defaultModel = "qwen4:35b-a3b"
	ollamaHome   = "https://ollama.com/download"
)

// Selection identifies the advisor chosen by the user. Callers should report
// its attribution only after Explain succeeds.
type Selection struct {
	Harness string
	Model   string
	local   *localSession
	claude  *claudeSession
}

type localSession struct {
	mu    sync.Mutex
	ui    terminal
	model *LocalModel
}

type discovery struct {
	reachable   bool
	installed   func(string) bool
	codexModels func() []string
	hardware    func() hardwareInfo
	client      *http.Client
	claude      *claudeCLI

	scan   func(context.Context) serverScan
	remote func(encrypted bool) *http.Client
	disk   func() diskInfo
	lookup func(context.Context) ([]variant, error)
	// install runs the official Ollama installer. Nil means print only.
	install func(context.Context) error
}

// Choose discovers advisor options and asks the user which one to use. It
// requests separate consent for capabilities checks, model discovery and pulls.
func Choose(in *bufio.Reader, out io.Writer) (Selection, error) {
	return choose(terminal{in: in, out: out}, localDiscovery())
}

// ChooseWithRuntime recognizes API-only runtimes found by the full-screen
// wizard, which owns the terminal. An installer cannot run there.
func ChooseWithRuntime(in *bufio.Reader, out io.Writer, reachable bool) (Selection, error) {
	d := localDiscovery()
	d.reachable, d.install = reachable, nil
	return choose(terminal{in: in, out: out}, d)
}

func localDiscovery() discovery {
	client := ollamaClient()
	return discovery{
		installed: harnessInstalled, codexModels: cachedCodexModels,
		hardware: describeHardware, client: client, claude: findClaude(),
		scan: func(ctx context.Context) serverScan {
			return scanServers(ctx, client, products, func(ctx context.Context) processScan { return localProcesses(ctx, runtime.GOOS) })
		},
		remote: remoteClient, disk: modelDisk, install: runInstaller,
		lookup: func(ctx context.Context) ([]variant, error) { return lookupVariants(ctx, registryClient()) },
	}
}

func choose(ui terminal, d discovery) (Selection, error) {
	var menu strings.Builder
	hardware := d.hardware()
	fmt.Fprintln(&menu, "Advisor")
	fmt.Fprintf(&menu, "Hardware: %s\n", hardware)
	ollamaInstalled := d.reachable || d.installed("ollama")
	if d.claude == nil && d.installed("claude") {
		fmt.Fprintln(&menu, "Claude detected outside a trusted installation. Ranking unavailable.")
	}
	if d.installed("codex") {
		fmt.Fprintln(&menu, "Codex detected. Text-only isolation could not be verified.")
		if models := d.codexModels(); len(models) > 0 {
			fmt.Fprintf(&menu, "Codex cached model list (current availability unverified): %s\n", strings.Join(models, ", "))
		}
	}
	if !ollamaInstalled {
		fmt.Fprintf(&menu, "Ollama installation undetected. Official installer: %s\n", ollamaHome)
	}
	if err := ui.say(menu.String()); err != nil {
		return Selection{}, err
	}

	defaultChoice := "1"
	if ollamaInstalled {
		defaultChoice = "2"
	} else if d.claude != nil {
		defaultChoice = "4"
	}
	options := "1. Built-in (offline)\n2. Local model on this computer (Ollama, LM Studio, llama.cpp, vLLM and similar)\n3. Model server on another machine\n"
	choices := "Enter 1, 2, or 3.\n"
	if d.claude != nil {
		options += "4. Claude Code (restricted text-only; billed inference)\n"
		choices = "Enter 1, 2, 3, or 4.\n"
	}
	for {
		choice, err := ui.ask(options + "Choose an advisor [" + defaultChoice + "]: ")
		if err != nil {
			return Selection{}, err
		}
		if choice == "" {
			choice = defaultChoice
		}
		switch choice {
		case "1":
			return Selection{Harness: "builtin", Model: "none"}, nil
		case "2", "3", "4":
			var sel Selection
			switch choice {
			case "4":
				if d.claude == nil {
					if err := ui.say(choices); err != nil {
						return Selection{}, err
					}
					continue
				}
				sel, err = chooseClaude(ui, *d.claude)
			default:
				sel, err = chooseLocal(ui, d, choice == "3")
			}
			if !errors.Is(err, errBack) {
				return sel, err
			}
			defaultChoice = "1"
		default:
			if err := ui.say(choices); err != nil {
				return Selection{}, err
			}
		}
	}
}

var (
	errBack = errors.New("return to advisor menu")
	// The rest of a line that is too long must never answer the next question.
	errLongLine = errors.New("advisor input line too long")
)

func chooseLocal(ui terminal, d discovery, remote bool) (Selection, error) {
	r := LocalRequest{
		LAN: remote, Menu: true, Data: "control results", Confirm: ui.confirm, Always: ui.confirm, Ask: ui.ask,
		Say: func(text string) { _ = ui.say(text) },
	}
	if remote {
		address, err := ui.ask("URL of the remote model server, for example http://192.168.1.20:11434 (blank to go back): ")
		if err != nil {
			return Selection{}, err
		}
		if address == "" {
			return Selection{}, errBack
		}
		r.Endpoint = address
	}
	model, _, err := d.connect(context.Background(), r)
	if errors.Is(err, errBack) || errors.Is(err, io.EOF) || errors.Is(err, errLongLine) {
		return Selection{}, err
	}
	if err != nil {
		return Selection{}, backWithMessage(ui, "No local model selected: "+err.Error()+".\n")
	}
	harness := "local"
	if model.info.Server == productOllama {
		harness = "ollama"
	}
	return Selection{Harness: harness, Model: model.info.Name, local: &localSession{ui: ui, model: model}}, nil
}

func backWithMessage(ui terminal, message string) error {
	if err := ui.say(message); err != nil {
		return err
	}
	return errBack
}

type terminal struct {
	in  *bufio.Reader
	out io.Writer
}

func (t terminal) say(message string) error {
	_, err := io.WriteString(t.out, message)
	return err
}

func (t terminal) ask(prompt string) (string, error) {
	if err := t.say(prompt); err != nil {
		return "", err
	}
	line, err := t.in.ReadSlice('\n')
	if errors.Is(err, bufio.ErrBufferFull) || len(line) > 1024 {
		return "", errLongLine
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(line)), nil
}

func (t terminal) confirm(prompt string) (bool, error) {
	answer, err := t.ask(prompt + " [y/N]: ")
	return strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes"), err
}
