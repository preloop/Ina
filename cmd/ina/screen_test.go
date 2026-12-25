package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestScreenLayout(t *testing.T) {
	var list strings.Builder
	for i := 1; i <= 100; i++ {
		fmt.Fprintf(&list, "%d. repo-%03d\n", i, i)
	}
	list.WriteString("Projects: 1,2 / all / [cancel]")
	for _, size := range [][2]int{{16, 4}, {32, 8}, {55, 12}, {80, 24}, {120, 40}} {
		var all strings.Builder
		for i := 0; ; i++ {
			frame, page, pages := layout(list.String(), 1, size[0], size[1], i)
			if page != i || !strings.Contains(frame, "01 Discover") || pages > 110 {
				t.Fatalf("invalid page %d/%d at %v", page, pages, size)
			}
			if size[0] >= 55 && (!strings.Contains(frame, "INA // LOCAL REVIEW") || !strings.Contains(frame, "Projects:")) {
				t.Fatal("missing title or pinned prompt")
			}
			all.WriteString(frame)
			if page+1 == pages {
				break
			}
		}
		for i := 1; i <= 100; i++ {
			if strings.Count(all.String(), fmt.Sprintf("repo-%03d", i)) != 1 {
				t.Fatalf("project %d at %v", i, size)
			}
		}
	}
	if lines := wrap("git界\x1b[2J", 5); strings.Join(lines, "|") != "git界|?[2J" {
		t.Fatal(lines)
	}
}

func fakeScreen(in string, out io.Writer) *screen {
	return &screen{input: bufio.NewReader(strings.NewReader(in)), output: out,
		size: func() (int, int, bool) { return 32, 8, true }, step: 4}
}

func TestScreenConsent(t *testing.T) {
	for _, tc := range []struct {
		input string
		yes   bool
	}{
		{"y\n", false}, {"n\n", false}, {">\n<\n>\ny", false}, {">\n<\n>\ny\n", true},
	} {
		var out bytes.Buffer
		s := fakeScreen(tc.input, &out)
		w := wizard{in: bufio.NewReader(s), out: s}
		fmt.Fprint(s, "Exact POST\nline2\nline3\nline4\nlast\n")
		if w.yes("Send this exact report?") != tc.yes {
			t.Errorf("input %q", tc.input)
		}
		if tc.yes && !strings.Contains(out.String(), "last") {
			t.Fatal("missing preview")
		}
	}
}

func TestScreenResizeAndRestore(t *testing.T) {
	var out bytes.Buffer
	s := fakeScreen("y\nn\n", &out)
	count := 0
	s.size = func() (int, int, bool) {
		count++
		if count == 1 {
			return 10, 2, true
		}
		return 80, 24, true
	}
	s.share("orbit", "/example/reports")
	w := wizard{in: bufio.NewReader(s), out: s}
	if w.yes("Send?") {
		t.Fatal("accepted invisible consent")
	}
	s.restore()
	s.restore()
	before, after, ok := strings.Cut(out.String(), leaveScreen)
	if !ok || !strings.Contains(before, "Resize") || !strings.Contains(after, "/example/reports") || strings.Contains(after, leaveScreen) {
		t.Fatal(out.String())
	}
}

func TestScreenPlain(t *testing.T) {
	t.Setenv("TERM", "dumb")
	if colorTerminal() {
		t.Fatal("dumb terminal")
	}
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("NO_COLOR", "1")
	if colorTerminal() {
		t.Fatal("NO_COLOR")
	}
}
