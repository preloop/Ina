// Package advisor explains the results of Ina's control checks.
package advisor

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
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
	ollama  *ollamaSession
	claude  *claudeSession
}

type ollamaSession struct {
	mu     sync.Mutex
	ui     terminal
	server ollamaServer
	model  string
}

type discovery struct {
	reachable   bool
	installed   func(string) bool
	codexModels func() []string
	hardware    func() hardwareInfo
	client      *http.Client
	claude      *claudeCLI
}

// Choose discovers advisor options and asks the user which one to use. It
// requests separate consent for capabilities checks, model discovery and pulls.
func Choose(in *bufio.Reader, out io.Writer) (Selection, error) {
	return ChooseWithRuntime(in, out, false)
}

// ChooseWithRuntime recognizes API-only runtimes found by the wizard.
func ChooseWithRuntime(in *bufio.Reader, out io.Writer, reachable bool) (Selection, error) {
	d := localDiscovery()
	d.reachable = reachable
	return choose(terminal{in: in, out: out}, d)
}

func localDiscovery() discovery {
	return discovery{
		installed: harnessInstalled, codexModels: cachedCodexModels,
		hardware: describeHardware, client: ollamaClient(), claude: findClaude(),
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
	options := "1. Built-in (offline)\n2. Ollama on this computer\n3. Ollama on a private LAN\n"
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
				sel, err = chooseOllama(ui, d.client, choice == "3")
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

var errBack = errors.New("return to advisor menu")

func chooseOllama(ui terminal, client *http.Client, lan bool) (Selection, error) {
	address := localOllama
	if lan {
		var err error
		address, err = ui.ask("Private Ollama HTTP endpoint (literal IP and optional port, blank to go back): ")
		if err != nil {
			return Selection{}, err
		}
		if address == "" {
			return Selection{}, errBack
		}
	}
	base, err := ollamaEndpoint(address, lan)
	if err != nil {
		return Selection{}, backWithMessage(ui, "Enter an HTTP URL with a private LAN IP address.\n")
	}
	server := ollamaServer{base: base, client: client}
	ok, err := ui.confirm(fmt.Sprintf("Check installed and running models and their capabilities at %s? This sends no control results.", base))
	if err != nil {
		return Selection{}, err
	}
	if !ok {
		return Selection{}, backWithMessage(ui, "Ollama discovery declined.\n")
	}
	models, err := server.list(context.Background(), "/api/tags")
	if err != nil {
		message := "Ollama model discovery failed. Check that the selected Ollama service is running.\n"
		if !lan {
			message += "Open the Ollama app or run ollama serve in another terminal, then select local Ollama again.\nOfficial installer: " + ollamaHome + "\n"
		}
		return Selection{}, backWithMessage(ui, message)
	}
	model, err := chooseModel(ui, server, models, lan)
	if err != nil {
		return Selection{}, err
	}
	return Selection{Harness: "ollama", Model: model, ollama: &ollamaSession{
		ui: ui, server: server, model: model,
	}}, nil
}

func chooseModel(ui terminal, server ollamaServer, models []string, lan bool) (string, error) {
	var menu strings.Builder
	preferred := server.runningCompletion(models)
	models = menuModels(models, preferred)
	if preferred != "" {
		fmt.Fprintf(&menu, "Already running: %s (text generation). Press Enter to use it. Ranking quality untested.\n", preferred)
	} else if !lan && !slices.Contains(models, defaultModel) {
		fmt.Fprintf(&menu, "Optional model: %s (~37 GB download). Check free disk and memory before downloading.\n", defaultModel)
	}
	if len(models) == 0 {
		fmt.Fprintln(&menu, "No eligible installed models found.")
	}
	def := ""
	for i, model := range models {
		if model == preferred || (preferred == "" && model == defaultModel && !lan) {
			def = strconv.Itoa(i + 1)
		}
		fmt.Fprintf(&menu, "%d. %s\n", i+1, model)
	}
	canPull := def == "" && !lan
	if canPull {
		fmt.Fprintf(&menu, "p. Download %s with local Ollama\n", defaultModel)
	}
	fmt.Fprintln(&menu, "0. Back to advisor choice")
	if def == "" {
		def = "0"
	}
	fmt.Fprintf(&menu, "Choose a model [%s]: ", def)
	for {
		choice, err := ui.ask(menu.String())
		if err != nil {
			return "", err
		}
		if choice == "" {
			choice = def
		}
		if choice == "0" {
			return "", errBack
		}
		if choice == "p" && canPull {
			return pullDefault(ui, server)
		}
		index, err := strconv.Atoi(choice)
		if err == nil && index >= 1 && index <= len(models) {
			return models[index-1], nil
		}
		if err := ui.say("Enter one of the model menu choices.\n"); err != nil {
			return "", err
		}
	}
}

func pullDefault(ui terminal, server ollamaServer) (string, error) {
	ok, err := ui.confirm("Allow local Ollama to contact its model registry and download " + defaultModel + " (~37 GB)?")
	if err != nil {
		return "", err
	}
	if !ok {
		return "", backWithMessage(ui, "Ollama download declined.\n")
	}
	if err := ui.say("Waiting for the local Ollama download (up to 60 minutes).\n"); err != nil {
		return "", err
	}
	if err := server.pull(context.Background(), defaultModel); err != nil {
		return "", err
	}
	return defaultModel, nil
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
		return "", errors.New("advisor input line too long")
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
