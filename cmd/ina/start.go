package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"ina.sh/ina/internal/advisor"
	"ina.sh/ina/internal/plan"
	"ina.sh/ina/internal/privacy"
	"ina.sh/ina/internal/review"
)

// A character device alone could also be /dev/null.
func terminal(input io.Reader) bool {
	file, ok := input.(*os.File)
	if !ok || file == nil {
		return false
	}
	_, _, ok = window(file)
	return ok
}

func window(file *os.File) (int, int, bool) {
	var size [4]uint16
	_, _, errno := syscall.Syscall(
		syscall.SYS_IOCTL, file.Fd(), syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&size)),
	)
	return int(size[1]), int(size[0]), errno == 0
}

type guide struct {
	harness, model string
	explain        func(context.Context, []byte) (string, error)
}

func chooseGuide(in *bufio.Reader, out io.Writer) (guide, error) {
	s, err := advisor.Choose(in, out)
	return guide{s.Harness, s.Model, s.Explain}, err
}

type wizard struct {
	screen    *screen
	in        *bufio.Reader
	out       io.Writer
	transport http.RoundTripper
	choose    func(*bufio.Reader, io.Writer) (guide, error)
	assess    func(string) (review.Record, error)
	render    func(review.Record) ([]byte, error)
}

func start(input io.Reader, out io.Writer, transport http.RoundTripper) int {
	cwd, err := filepath.Abs(".")
	if err != nil || input == nil {
		return 2
	}
	w := wizard{
		in: bufio.NewReader(input), out: out, transport: transport,
		choose: chooseGuide, assess: review.Assess, render: review.HTML,
	}
	if file, ok := out.(*os.File); ok && file != nil && terminal(input) && colorTerminal() {
		if cols, rows, ok := window(file); ok && cols >= minCols && rows >= minRows {
			w.screen = &screen{
				input: w.in, output: file,
				size: func() (int, int, bool) { return window(file) },
			}
			closeScreen := w.screen.open()
			defer closeScreen()
			w.in, w.out = bufio.NewReader(w.screen), w.screen
		}
	}
	return w.run(cwd)
}

// An incomplete answer must never authorize publication.
func (w *wizard) ask(prompt string) string {
	if _, err := fmt.Fprint(w.out, prompt); err != nil {
		return ""
	}
	line, err := w.in.ReadSlice('\n')
	if err != nil {
		w.in.Reset(strings.NewReader(""))
		return ""
	}
	return strings.TrimSpace(string(line))
}

func (w *wizard) run(base string) int {
	if w.screen != nil {
		w.screen.begin(1, "Looking for Git projects...")
		summary, online := advisor.DiscoverSummary()
		fmt.Fprintln(w.out, summary)
		if online {
			w.choose = func(in *bufio.Reader, out io.Writer) (guide, error) {
				s, err := advisor.ChooseWithRuntime(in, out, true)
				return guide{s.Harness, s.Model, s.Explain}, err
			}
		}
	} else {
		fmt.Fprintln(w.out, "ina · Local review — nothing is shared by default.")
	}
	roots := discover(base, w.out)
	if len(roots) == 0 {
		fmt.Fprintln(w.out, "No Git projects found. Try ina start in a project.")
		return 0
	}
	if w.screen != nil {
		fmt.Fprintf(w.out, "\nGit projects  //  %d\n", len(roots))
	}
	for i, root := range roots {
		rel, _ := filepath.Rel(base, root)
		if privacy.Sensitive(rel) {
			rel = "[private project]"
		}
		fmt.Fprintf(w.out, "%d. %q\n", i+1, rel)
	}
	prompt := "Projects (comma-separated numbers, all, or cancel) [cancel]: "
	var menu string
	if w.screen != nil {
		prompt = "Projects: 1,2 / all / [cancel]"
		menu = w.screen.pending.String()
	}
	for {
		line := w.ask(prompt)
		selected, ok := selectRoots(line, roots)
		if ok {
			roots = selected
			break
		}
		fmt.Fprintln(w.out, "Choose only numbers shown above, all, or cancel.")
		fmt.Fprint(w.out, menu)
	}
	if len(roots) == 0 {
		return 0
	}
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		fmt.Fprintln(w.out, "Cannot locate a private home directory.")
		return 2
	}
	home, err = plan.Outside(home, roots)
	if err != nil {
		fmt.Fprintln(w.out, "Reports require a home directory outside Git checkouts.")
		return 2
	}
	if w.screen != nil {
		w.screen.begin(2, "Checking advisor options...")
	}
	fmt.Fprintln(w.out, "Optional advisors receive only finding IDs and statuses.")
	g, err := w.choose(w.in, w.out)
	if err != nil {
		fmt.Fprintln(w.out, "Advisor selection stopped. No projects reviewed.")
		return 2
	}
	code := 0
	for i, root := range roots {
		rel, _ := filepath.Rel(base, root)
		if privacy.Sensitive(rel) {
			rel = "[private project]"
		}
		if w.screen != nil {
			w.screen.begin(3, fmt.Sprintf("Reviewing %d/%d  %q", i+1, len(roots), rel))
		}
		fmt.Fprintf(w.out, "\nReviewing %q\n", rel)
		if !w.project(root, home, g) {
			code = 1
		}
	}
	return code
}

func (w *wizard) project(root, home string, g guide) bool {
	r, err := w.assess(root)
	if err != nil {
		fmt.Fprintln(w.out, "Assessment failed. Check project access and retry.")
		return false
	}
	r.Harness, r.Model = "builtin", "none"
	for _, f := range r.Findings {
		fmt.Fprintf(w.out, "[%s] %s — %s\n", f.Status, f.ID, f.Evidence)
		if loc, ok := r.Private[f.ID]; ok {
			fmt.Fprintf(w.out, "  Private · %s (showing %d of %d)\n", loc.Reason, len(loc.Paths), loc.Total)
			for _, file := range loc.Paths {
				fmt.Fprintf(w.out, "    %q\n", file)
			}
		}
		fmt.Fprintf(w.out, "  Next: %s\n", f.Action)
	}
	var explanation string
	if g.harness != "builtin" && g.model != "none" {
		text, err := g.describe(r.Findings)
		if err != nil || strings.TrimSpace(text) == "" {
			fmt.Fprintln(w.out, "Explanation unavailable. Keeping the built-in assessment.")
		} else {
			explanation = text
			r.Harness, r.Model = g.harness, g.model
		}
	}
	dir, err := w.save(home, r, explanation)
	if err != nil {
		fmt.Fprintln(w.out, "Could not save private reports. Skipping sharing.")
		return false
	}
	if w.screen != nil {
		w.screen.share(r.Repo, dir)
	}
	fmt.Fprintf(w.out, "Private reports in %q (review.json, review.html, private catalog files, screenshot.html without evidence paths", dir)
	if explanation != "" {
		fmt.Fprint(w.out, ", explanation.txt — unverified advisor text")
	}
	fmt.Fprintln(w.out, ")")
	return w.offerShare(dir, r)
}

func (g guide) describe(findings []review.Finding) (string, error) {
	type signal struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	signals := make([]signal, len(findings))
	for i, f := range findings {
		signals[i] = signal{f.ID, f.Status}
	}
	data, err := json.Marshal(signals)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return g.explain(ctx, data)
}

func (w *wizard) save(
	home string, r review.Record, explanation string,
) (string, error) {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return "", err
	}
	page, err := w.render(r)
	if err != nil {
		return "", err
	}
	// Render the screenshot view from the same fields as the upload preview.
	r.Private = nil
	screenshot, err := w.render(r)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(home, ".ina-review-")
	if err != nil {
		return "", err
	}
	files := map[string][]byte{"review.json": data, "review.html": page, "screenshot.html": screenshot}
	if explanation != "" {
		files["explanation.txt"] = []byte(explanation)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), body, 0600); err != nil {
			os.RemoveAll(dir)
			return "", err
		}
	}
	if err := saveReviewCatalog(dir, r); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}
