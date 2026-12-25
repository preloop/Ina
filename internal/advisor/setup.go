package advisor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	installerURL     = "https://ollama.com/install.sh"
	installerCommand = "curl -fsSL " + installerURL + " | sh"
)

// errNoServer ends a search without a server. Callers continue without a model.
var errNoServer = errors.New("no model server was found or chosen")

// connect finds a model for the request: at the named endpoint, or on this
// machine, or on a remote server the user names. Every download, installation
// and remote contact needs its own yes, which --yes never gives.
func (d discovery) connect(ctx context.Context, r LocalRequest) (*LocalModel, []string, error) {
	if r.Confirm == nil {
		return nil, nil, errors.New("model discovery needs consent")
	}
	if r.Say == nil {
		r.Say = func(string) {}
	}
	if r.Always == nil {
		r.Always = func(string) (bool, error) { return false, nil }
	}
	if r.Data == "" {
		r.Data = "source excerpts"
	}
	if r.Endpoint != "" {
		c, err := d.open(ctx, r, r.Endpoint, r.LAN)
		if err != nil {
			return nil, nil, err
		}
		return d.pick(ctx, r, []connection{c})
	}
	ok, err := r.Confirm("Look for model servers on this machine? Ina asks standard loopback ports for a model list and reads the process list. This changes nothing and sends no " + r.Data + ".")
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return nil, nil, errors.New("model discovery declined")
	}
	scan := d.scan(ctx)
	r.Say(scan.report())
	if len(scan.servers) > 0 {
		return d.pick(ctx, r, scan.servers)
	}
	return d.nothingFound(ctx, r)
}

// open contacts one named server after consent.
func (d discovery) open(ctx context.Context, r LocalRequest, address string, remote bool) (connection, error) {
	base, err := parseEndpoint(address, remote)
	switch {
	case errors.Is(err, errRemoteAddress):
		return connection{}, err
	case err != nil && remote:
		return connection{}, errors.New("the remote model endpoint must be an HTTPS URL, or an HTTP URL with a private LAN IP address or name, without a path")
	case err != nil:
		return connection{}, errors.New("the model endpoint must be an HTTP URL with a literal loopback IP address")
	}
	question := fmt.Sprintf("Check installed and running models and their capabilities at %s? This sends no %s.", base, r.Data)
	client, ask := d.client, r.Confirm
	if remote {
		client, ask = d.remote(strings.HasPrefix(base, "https:")), r.Always
		r.Say(remoteNotice(base, r.Data))
	}
	ok, err := ask(question)
	if err != nil {
		return connection{}, err
	}
	if !ok {
		return connection{}, errors.New("model discovery declined")
	}
	c, err := connectTo(ctx, client, base, "")
	c.remote = remote
	return c, err
}

func remoteNotice(base, data string) string {
	if strings.HasPrefix(base, "https:") {
		return fmt.Sprintf("A model server on another machine receives %s over HTTPS. Its operator can read them. Use only a server you trust.\n", data)
	}
	return fmt.Sprintf("A model server on the network receives %s over plain HTTP. Use only a server you trust on a private network.\n", data)
}

// nothingFound explains what this machine could run, then asks for a remote
// server. It installs Ollama only after a separate yes.
func (d discovery) nothingFound(ctx context.Context, r LocalRequest) (*LocalModel, []string, error) {
	variants, source, err := d.variants(ctx, r)
	if err != nil {
		return nil, nil, err
	}
	hardware := d.hardware()
	r.Say(capacityReport(hardware, d.disk(), variants, source))
	best, fits := hardware.recommend(variants)
	present := d.installed("ollama")
	if present {
		r.Say("Ollama is installed, but no server answered. Open the Ollama app or run ollama serve in another terminal, then try again.\n")
	} else {
		guide := "Ollama is not installed. Official instructions: " + ollamaHome + "\n  " + installerCommand + "\n"
		if fits {
			guide += "Then: ollama pull " + best.model() + "\n"
		}
		r.Say(guide)
	}
	if r.Ask == nil {
		return nil, nil, errNoServer
	}
	prompt := "URL of a remote model server, for example an Ollama server where Ina can pull and run the model (http://192.168.1.20:11434)"
	offer := !present && d.install != nil
	if offer {
		prompt += ", or install to set up Ollama on this computer"
	}
	for range 5 {
		answer, err := r.Ask(prompt + ". Leave blank to go on without: ")
		if err != nil {
			return nil, nil, err
		}
		var c connection
		switch {
		case answer == "":
			return nil, nil, errNoServer
		case answer == "install" && offer:
			c, err = d.installOllama(ctx, r)
		default:
			c, err = d.open(ctx, r, answer, true)
		}
		if err == nil {
			return d.pick(ctx, r, []connection{c})
		}
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		r.Say("Not connected: " + err.Error() + ".\n")
	}
	return nil, nil, errNoServer
}

func (d discovery) installOllama(ctx context.Context, r LocalRequest) (connection, error) {
	ok, err := r.Always("Run the official Ollama installer now (" + installerCommand + ")? It downloads a script from ollama.com and runs it. It can ask for an administrator password and starts a background service.")
	if err != nil {
		return connection{}, err
	}
	if !ok {
		return connection{}, errors.New("installation declined")
	}
	r.Say("Waiting for the Ollama installer.\n")
	if err := d.install(ctx); err != nil {
		return connection{}, errors.New("the installer did not finish")
	}
	var c connection
	for range 15 {
		if c, err = connectTo(ctx, d.client, localOllama, productOllama); err == nil {
			return c, nil
		}
		select {
		case <-ctx.Done():
			return connection{}, ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return connection{}, errors.New("Ollama is installed but does not answer yet. Open the Ollama app or run ollama serve")
}

func runInstaller(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", installerCommand)
	cmd.Dir = "/"
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

// variants returns the published builds, looked up after consent or from the
// built-in table, and says which.
func (d discovery) variants(ctx context.Context, r LocalRequest) ([]variant, string, error) {
	builtin := "built-in table of " + variantsDate
	if r.Ask == nil {
		return publishedVariants, builtin, nil
	}
	ok, err := r.Always("Look up the current variants and sizes of " + defaultModel + " at ollama.com and registry.ollama.ai? Only the model name is sent. Without it Ina uses its " + builtin + ".")
	if err != nil {
		return nil, "", err
	}
	if ok {
		found, err := d.lookup(ctx)
		if err == nil {
			return found, "from registry.ollama.ai, read now", nil
		}
		builtin += ", because the lookup failed"
	}
	return publishedVariants, builtin, nil
}

type option struct {
	connection
	id string
}

// pick selects the named model, or the one that is loaded, or asks.
func (d discovery) pick(ctx context.Context, r LocalRequest, servers []connection) (*LocalModel, []string, error) {
	var all []string
	var options, loaded []option
	for _, c := range servers {
		all = append(all, c.models...)
		if c.running != "" {
			loaded = append(loaded, option{c, c.running})
		}
		for _, id := range menuModels(c.models, c.running) {
			options = append(options, option{c, id})
		}
	}
	slices.Sort(all)
	all = slices.Compact(all)
	if r.Model != "" {
		if !safeModel(servedLabel(r.Model)) || !servedID.MatchString(r.Model) {
			return nil, all, errors.New("invalid model name")
		}
		// An exact ID on any server comes before a short name.
		for _, same := range []func(string) bool{
			func(id string) bool { return id == r.Model },
			func(id string) bool { return servedLabel(id) == r.Model },
		} {
			for _, c := range servers {
				if index := slices.IndexFunc(c.models, same); index >= 0 {
					return use(ctx, option{c, c.models[index]}, all)
				}
			}
		}
		if index := pullable(servers); index >= 0 && r.Ask != nil && strings.HasPrefix(r.Model, defaultRepository+":"+defaultFamily) {
			return d.pull(ctx, r, servers[index], r.Model, all)
		}
		return nil, all, ErrNoLocalModel
	}
	if len(loaded) > 0 && (r.Ask == nil || !r.Menu) {
		return use(ctx, loaded[0], all)
	}
	if r.Ask == nil {
		return nil, all, ErrNoLocalModel
	}
	return d.menu(ctx, r, servers, options, loaded, all)
}

func pullable(servers []connection) int {
	return slices.IndexFunc(servers, func(c connection) bool { return c.product == productOllama })
}

func (d discovery) menu(ctx context.Context, r LocalRequest, servers []connection, options, loaded []option, all []string) (*LocalModel, []string, error) {
	var menu strings.Builder
	if len(options) == 0 {
		fmt.Fprintln(&menu, "No eligible installed models found.")
	}
	if len(loaded) > 0 {
		fmt.Fprintf(&menu, "Already running: %s (text generation). Press Enter to use it. Answer quality untested.\n", servedLabel(loaded[0].id))
	}
	def := "0"
	for i, o := range options {
		preferred := len(loaded) > 0 && o.id == loaded[0].id && o.server.address() == loaded[0].server.address()
		if preferred || len(loaded) == 0 && def == "0" && o.id == defaultModel {
			def = strconv.Itoa(i + 1)
		}
		fmt.Fprintf(&menu, "%d. %s", i+1, o.id)
		if len(servers) > 1 {
			fmt.Fprintf(&menu, " (%s)", o.connection)
		}
		fmt.Fprintln(&menu)
	}
	target := pullable(servers)
	if target >= 0 && slices.ContainsFunc(options, func(o option) bool { return o.id == defaultModel }) {
		target = -1
	}
	if target >= 0 {
		fmt.Fprintf(&menu, "p. Check capacity for %s and download it with %s\n", defaultModel, servers[target])
	}
	fmt.Fprintf(&menu, "r. Use a model server on another machine\n0. Go back without a model\nChoose a model [%s]: ", def)
	for {
		choice, err := r.Ask(menu.String())
		if err != nil {
			return nil, all, err
		}
		if choice == "" {
			choice = def
		}
		switch {
		case choice == "0":
			return nil, all, errBack
		case choice == "p" && target >= 0:
			return d.pull(ctx, r, servers[target], "", all)
		case choice == "r":
			address, err := r.Ask("URL of the remote model server (blank to go back): ")
			if err != nil {
				return nil, all, err
			}
			if address == "" {
				continue
			}
			c, err := d.open(ctx, r, address, true)
			if err != nil {
				r.Say("Not connected: " + err.Error() + ".\n")
				continue
			}
			return d.pick(ctx, r, []connection{c})
		}
		if index, err := strconv.Atoi(choice); err == nil && index >= 1 && index <= len(options) {
			return use(ctx, options[index-1], all)
		}
		r.Say("Enter one of the model menu choices.\n")
	}
}

// pull rates the variants for the server and downloads one after a yes.
func (d discovery) pull(ctx context.Context, r LocalRequest, c connection, wanted string, all []string) (*LocalModel, []string, error) {
	server, ok := c.server.(ollamaServer)
	if !ok {
		return nil, all, ErrNoLocalModel
	}
	variants, source, err := d.variants(ctx, r)
	if err != nil {
		return nil, all, err
	}
	chosen, _ := hardwareInfo{}.recommend(variants)
	destination := "on the remote server, whose free disk is unknown"
	if c.remote {
		r.Say(remoteCapacity(server.loaded(ctx), variants, source))
	} else {
		hardware, disk := d.hardware(), d.disk()
		r.Say(capacityReport(hardware, disk, variants, source))
		if best, fits := hardware.recommend(variants); fits {
			chosen = best
		}
		destination = "in its model store on this machine, free disk unknown"
		if disk.known {
			destination = fmt.Sprintf("in its model store on this machine, %s free at %q", gigabytes(disk.free), disk.path)
		}
	}
	name, bytes, size := chosen.model(), chosen.bytes, fmt.Sprintf("%s, %s", chosen.quant, gigabytes(chosen.bytes))
	if wanted != "" {
		name, bytes, size = wanted, 0, "size unknown"
		if index := slices.IndexFunc(variants, func(v variant) bool { return v.model() == wanted }); index >= 0 {
			bytes = variants[index].bytes
			size = variants[index].quant + ", " + gigabytes(variants[index].bytes)
		}
	}
	ok, err = r.Always(fmt.Sprintf("Pull %s (%s) through %s? Ollama downloads it from its model registry and keeps it %s.", name, size, c, destination))
	if err != nil {
		return nil, all, err
	}
	if !ok {
		r.Say("Model download declined.\n")
		return nil, all, errBack
	}
	r.Say("Waiting for the model download (up to 6 hours).\n")
	shown, step := uint64(0), max(bytes/10, 1e9)
	if err := server.pull(ctx, name, func(arrived uint64) {
		if arrived < shown+step {
			return
		}
		shown = arrived
		of := ""
		if bytes >= arrived {
			of = " of " + gigabytes(bytes)
		}
		r.Say("Waiting for the model download: " + gigabytes(arrived) + of + "\n")
	}); err != nil {
		return nil, all, err
	}
	return use(ctx, option{c, name}, append(all, name))
}

func use(ctx context.Context, o option, all []string) (*LocalModel, []string, error) {
	info, err := o.server.describe(ctx, o.id)
	if err != nil {
		return nil, all, err
	}
	info.Endpoint, info.Server, info.LAN, info.WasRunning = o.server.address(), o.product, o.remote, o.id == o.running
	return &LocalModel{server: o.server, info: info}, all, nil
}
