package advisor

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// connection is a model server that answered, with what it offers.
type connection struct {
	server  modelServer
	product string
	remote  bool
	models  []string
	running string
	how     string
}

// serverScan is the result of looking for model servers on this machine. It
// says what was checked as well as what was found.
type serverScan struct {
	ports     []string
	processes processScan
	servers   []connection
	notes     []string
}

const scanLimit = 6 * time.Second

// scanServers asks the standard loopback ports of known model servers and
// every loopback address a known server process listens on for a model list.
// Other processes are not contacted and nothing is changed.
func scanServers(ctx context.Context, client *http.Client, known []product, processes func(context.Context) processScan) serverScan {
	ctx, cancel := context.WithTimeout(ctx, scanLimit)
	defer cancel()
	type target struct {
		base, hint, how string
		pid             int
	}
	var scan serverScan
	var targets []target
	names := map[uint16][]string{}
	for _, p := range known {
		if p.port == 0 {
			continue
		}
		if names[p.port] == nil {
			targets = append(targets, target{base: fmt.Sprintf("http://127.0.0.1:%d", p.port), how: "standard port"})
		}
		names[p.port] = append(names[p.port], p.name)
	}
	for _, port := range slices.Sorted(maps.Keys(names)) {
		scan.ports = append(scan.ports, fmt.Sprintf("%d (%s)", port, strings.Join(names[port], ", ")))
	}
	scan.processes = processes(ctx)
	for _, p := range scan.processes.servers {
		reachable := false
		for _, address := range p.listen {
			base, ok := loopbackBase(address)
			if !ok {
				continue
			}
			reachable = true
			index := slices.IndexFunc(targets, func(t target) bool { return t.base == base })
			if index < 0 {
				if len(targets) < len(names)+maxKnown {
					targets = append(targets, target{base: base, hint: p.product, how: fmt.Sprintf("process %d", p.pid), pid: p.pid})
				}
			} else if targets[index].pid == 0 {
				targets[index].hint, targets[index].pid = p.product, p.pid
				targets[index].how += fmt.Sprintf(", process %d", p.pid)
			}
		}
		switch {
		case reachable:
		case len(p.listen) > 0:
			scan.notes = append(scan.notes, fmt.Sprintf("%s (process %d) listens on a network address only. Name that address as a remote server to use it.", p.product, p.pid))
		case p.hidden:
			scan.notes = append(scan.notes, fmt.Sprintf("%s (process %d) runs, but no listening address is visible without elevated privileges.", p.product, p.pid))
		default:
			scan.notes = append(scan.notes, fmt.Sprintf("%s (process %d) runs without a listening address.", p.product, p.pid))
		}
	}
	answers := make([]*connection, len(targets))
	notes := make([]string, len(targets))
	var wait sync.WaitGroup
	for index, t := range targets {
		wait.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			c, err := connectTo(ctx, client, t.base, t.hint)
			if err == nil {
				c.how = t.how
				answers[index] = &c
				return
			}
			// Any program may use a standard port. Only a known process that
			// does not answer is worth a line.
			if t.pid > 0 {
				reason := "gave no model list"
				var rejected statusError
				if errors.As(err, &rejected) {
					reason = "answered, but " + rejected.Error()
				}
				notes[index] = fmt.Sprintf("%s at %s (process %d) %s.", t.hint, t.base, t.pid, reason)
			}
		})
	}
	wait.Wait()
	for index := range targets {
		if answers[index] != nil {
			scan.servers = append(scan.servers, *answers[index])
		}
		if notes[index] != "" {
			scan.notes = append(scan.notes, notes[index])
		}
	}
	return scan
}

// connectTo identifies the server at base and reads its model lists.
func connectTo(ctx context.Context, client *http.Client, base, hint string) (connection, error) {
	server, name, err := identify(ctx, client, base, hint)
	if err != nil {
		return connection{}, err
	}
	models, err := server.installed(ctx)
	if err != nil {
		return connection{}, err
	}
	return connection{server: server, product: name, models: models, running: server.running(ctx, models)}, nil
}

func (c connection) String() string { return c.product + " at " + c.server.address() }

func (s serverScan) report() string {
	var out strings.Builder
	fmt.Fprintf(&out, "Checked: 127.0.0.1 ports %s\n", strings.Join(s.ports, ", "))
	if s.processes.err != "" {
		fmt.Fprintf(&out, "Not checked in full: %s\n", s.processes.err)
	}
	if s.processes.total > 0 {
		fmt.Fprintf(&out, "Checked: %d running processes, %d of a known model server, and the addresses they listen on\n", s.processes.total, len(s.processes.servers))
	}
	for _, c := range s.servers {
		models := "no eligible models"
		if len(c.models) > 0 {
			shown := c.models[:min(len(c.models), 6)]
			models = fmt.Sprintf("eligible models (%d): %s", len(c.models), strings.Join(shown, ", "))
			if len(shown) < len(c.models) {
				models += ", ..."
			}
		}
		if c.running != "" {
			models += ". Loaded: " + c.running
		}
		fmt.Fprintf(&out, "Found: %s (%s), %s\n", c, c.how, models)
	}
	for _, note := range s.notes {
		fmt.Fprintf(&out, "Note: %s\n", note)
	}
	if len(s.servers) == 0 {
		fmt.Fprintln(&out, "Found: no model server on this machine")
	}
	return out.String()
}
