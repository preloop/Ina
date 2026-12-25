package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"unicode"
)

func colorTerminal() bool {
	term := strings.ToLower(os.Getenv("TERM"))
	_, plain := os.LookupEnv("NO_COLOR")
	return !plain && term != "" && term != "dumb" && term != "unknown" && os.Getenv("CLICOLOR") != "0"
}

// Keep the terminal's normal line editing and signal handling. Buffer each
// question with its context, including questions issued by advisor.Choose.
type screen struct {
	input   *bufio.Reader
	output  io.Writer
	size    func() (int, int, bool)
	pending strings.Builder

	mu                sync.Mutex // protects the visible frame and persistent results during signals
	step, page, pages int
	visible           string
	results           strings.Builder
	closed            bool
}

const (
	minCols     = 16
	minRows     = 4
	enterScreen = "\x1b[?1049h"
	leaveScreen = "\x1b[0m\x1b[?1049l"
)

func (s *screen) open() func() {
	events := make(chan os.Signal, 4)
	signal.Notify(events, syscall.SIGWINCH, os.Interrupt, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGQUIT)
	fmt.Fprint(s.output, enterScreen)
	go func() {
		for event := range events {
			if event != syscall.SIGWINCH {
				s.restore()
				os.Exit(128 + int(event.(syscall.Signal)))
			}
			s.mu.Lock()
			s.draw()
			s.mu.Unlock()
		}
	}()
	return func() {
		s.finish()
		s.restore()
		signal.Stop(events)
		close(events)
	}
}

func (s *screen) restore() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		fmt.Fprint(s.output, leaveScreen, s.results.String())
	}
}

// Unprompted output (errors, receipts) must survive the alternate screen.
func (s *screen) finish() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.results.WriteString(s.pending.String())
	s.pending.Reset()
}

func (s *screen) begin(step int, status string) {
	s.finish()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.step, s.visible, s.page = step, status, 0
	s.draw()
}

func (s *screen) share(repo, dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.step = 4
	s.visible = "Private reports saved."
	fmt.Fprintf(&s.results, "%s · Private reports in %q\n", repo, dir)
}

func (s *screen) Write(p []byte) (int, error) {
	n, err := s.pending.Write(p)
	if strings.HasPrefix(string(p), "Waiting for ") {
		s.mu.Lock()
		s.visible = s.pending.String()
		err = s.draw()
		s.mu.Unlock()
	}
	return n, err
}

func (s *screen) draw() error {
	if s.step == 0 {
		return nil
	}
	if s.closed {
		return io.ErrClosedPipe
	}
	cols, rows, ok := s.size()
	if !ok {
		return io.ErrClosedPipe
	}
	frame, page, pages := layout(s.visible, s.step, cols, rows, s.page)
	s.page, s.pages = page, pages
	_, err := io.WriteString(s.output, frame)
	return err
}

// Read exactly one answer per frame. Never turn partial input into consent.
func (s *screen) Read(p []byte) (int, error) {
	s.mu.Lock()
	s.visible, s.page = s.pending.String(), 0
	s.pending.Reset()
	for {
		err := s.draw()
		s.mu.Unlock()
		if err != nil {
			return 0, err
		}
		line, err := s.input.ReadSlice('\n')
		if err != nil {
			return 0, err
		}
		if len(line) > len(p) {
			return 0, bufio.ErrBufferFull
		}
		s.mu.Lock()
		answer := strings.TrimSpace(string(line))
		if s.pages == 0 {
			// Ignore input while there isn't room to show the question.
			continue
		}
		if s.pages > 1 && (answer == ">" || answer == "<") {
			if answer == ">" {
				s.page++
			} else {
				s.page--
			}
			continue
		}
		// Do not accept affirmative consent before the entire disclosure
		// (including the exact upload preview) has been displayed.
		if s.page+1 < s.pages && strings.HasSuffix(s.visible, "[y/N]: ") &&
			(strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes")) {
			s.page++
			continue
		}
		s.mu.Unlock()
		return copy(p, line), nil
	}
}

const (
	acid  = "\x1b[1;38;2;224;255;46m"
	cyan  = "\x1b[38;2;66;231;255m"
	coral = "\x1b[1;38;2;255;99;121m"
	ink   = "\x1b[38;2;220;230;240m"
	dark  = "\x1b[48;2;12;16;24m"
	reset = "\x1b[0m"
)

// Reserve two cells for non-ASCII text so wide filenames cannot push the
// prompt off screen. Escape terminal controls even in external inventory.
func wrap(text string, width int) []string {
	var lines []string
	var line strings.Builder
	used, space, column := 0, 0, 0
	for _, r := range text {
		if r == '\n' {
			lines = append(lines, line.String())
			line.Reset()
			used, space = 0, 0
			continue
		}
		if !unicode.IsPrint(r) {
			r = '?'
		}
		cells := 1
		if r > 127 {
			cells = 2
		}
		if used+cells > width {
			part := line.String()
			line.Reset()
			if column >= width/2 && space > 0 && used-column+cells <= width {
				line.WriteString(part[space:])
				part = part[:space]
				used -= column
			} else {
				used = 0
			}
			lines = append(lines, part)
			space = 0
		}
		line.WriteRune(r)
		used += cells
		if r == ' ' {
			space, column = line.Len(), used
		}
	}
	return append(lines, line.String())
}

func layout(text string, step, cols, rows, page int) (string, int, int) {
	var b strings.Builder
	b.WriteString(reset + dark + "\x1b[H\x1b[2J")
	if cols < minCols || rows < minRows {
		b.WriteString(coral + "Resize" + reset)
		return b.String(), 0, 0
	}
	width := cols - 1
	row := 0
	put := func(color, line string) {
		row++
		fmt.Fprintf(&b, "\x1b[%d;1H%s%s%s", row, color, line, reset+dark)
	}
	steps := []string{"01 Discover", "02 Advisor", "03 Review", "04 Share"}
	if rows >= 9 && width >= 42 {
		if width >= 64 && rows >= 16 {
			put(cyan, "    .--^--.   "+coral+"//"+cyan+fmt.Sprintf(" %02d", step))
			put(cyan, "   [ "+acid+"O"+cyan+" |"+coral+"#"+cyan+" ]   "+acid+"INA // LOCAL REVIEW")
			put(cyan, "    '-[:]-'   "+ink+"Local checks  /  Optional advisor")
			row++
		} else {
			put(acid, "  INA // LOCAL REVIEW   "+cyan+"[="+coral+"o"+cyan+"|#=]")
		}
		if width >= 60 {
			var nav strings.Builder
			for i, label := range steps {
				color := cyan
				if i+1 == step {
					color = acid
				}
				nav.WriteString(color + "  " + label + "  ")
			}
			put(ink, nav.String())
		} else {
			put(cyan, "  "+steps[step-1])
		}
		put(cyan, strings.Repeat("-", width))
	} else {
		if width >= 34 {
			put(acid, "INA // LOCAL REVIEW   "+cyan+steps[step-1])
		} else {
			put(acid, steps[step-1])
		}
	}
	lines := wrap(text, width)
	body := rows - row - 2
	// Keep the question visible while paging through long menus and findings.
	var question []string
	if split := strings.LastIndexByte(text, '\n'); split >= 0 {
		tail := text[split+1:]
		if count := len(wrap(tail, width)); tail != "" && count < body && count <= 3 {
			question = lines[len(lines)-count:]
			lines = lines[:len(lines)-count]
			body -= count
		}
	}
	pages := (len(lines) + body - 1) / body
	page = max(0, min(page, pages-1))
	for _, line := range lines[page*body : min(len(lines), (page+1)*body)] {
		color := ink
		switch {
		case strings.HasPrefix(line, "[gap]"), strings.HasPrefix(line, "Choose only"):
			color = coral
		case strings.HasPrefix(line, "Git projects"), strings.HasPrefix(line, "[pass]"):
			color = acid
		case strings.HasPrefix(line, "Skipped"), strings.HasPrefix(line, "  Next:"), strings.HasPrefix(line, "Private reports"):
			color = cyan
		}
		put(color, line)
	}
	row = rows - 2 - len(question)
	for _, line := range question {
		put(acid, line)
	}
	hint := ""
	if pages > 1 {
		hint = fmt.Sprintf("< > %d/%d", page+1, pages)
		if width >= 32 {
			hint = fmt.Sprintf("< prev  > next  %d/%d", page+1, pages)
		}
	}
	if page+1 < pages && strings.HasSuffix(text, "[y/N]: ") && width >= 42 {
		hint += "  /  Read before yes"
	}
	if width >= len(hint)+22 && step != 4 {
		hint += strings.Repeat(" ", width-len(hint)-18) + "Private by default"
	}
	put(cyan, hint)
	put(acid, "> ")
	b.WriteString(reset)
	return b.String(), page, pages
}
