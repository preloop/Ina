package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"ina.sh/ina/internal/control"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const response = `[{"Control":"ci","Evidence":"ci-1","Action":"review-record"}]`

func TestMain(suite *testing.M) {
	if filepath.Base(os.Args[0]) != "reviewer" {
		os.Exit(suite.Run())
	}
	var request Request
	if json.NewDecoder(os.Stdin).Decode(&request) != nil || os.Getenv("INA_TEST_MARKER") != "" || os.Getenv("PATH") != "" {
		os.Exit(1)
	}
	if _, err := os.ReadFile("/etc/hosts"); err == nil {
		os.Exit(1)
	}
	if os.WriteFile("not-allowed", nil, 0600) == nil {
		os.Exit(1)
	}
	switch request.Items[0].Status {
	case "wait":
		time.Sleep(10 * time.Second)
	case "invalid":
		fmt.Print(strings.ReplaceAll(response, "ci-1", "ci-2"))
	default:
		fmt.Print(response)
	}
	os.Exit(0)
}

func TestExchange(test *testing.T) {
	data, _ := os.ReadFile("testdata/parity.json")
	var fixtures []struct{ Family, Control, Evidence string }
	if json.Unmarshal(data, &fixtures) != nil || len(fixtures) != 2 {
		test.Fatal("fixtures")
	}
	for _, fixture := range fixtures {
		request := Summary([]control.Result{{ID: fixture.Control, Reason: "private", Evidence: []control.Evidence{{ID: fixture.Evidence, Digest: "private"}}}})
		if strings.Contains(string(request.JSON()), "private") || len(request.Validate(strings.NewReader(response))) != 1 {
			test.Fatal(fixture.Family)
		}
		for _, bad := range []string{response + "[]", strings.ReplaceAll(response, "ci-1", "ci-2"), strings.ReplaceAll(response, "review-record", "unexpected"), strings.Repeat(" ", 4097) + response} {
			if request.Validate(strings.NewReader(bad)) != nil {
				test.Fatal("invalid response accepted")
			}
		}
	}
}

func TestProcess(test *testing.T) {
	if runtime.GOOS != "darwin" {
		test.Skip("macOS sandbox only")
	}
	test.Setenv("INA_TEST_MARKER", "not shared")
	base := test.TempDir()
	path := filepath.Join(base, "ina-review")
	exe, _ := os.Executable()
	data, err := os.ReadFile(exe)
	if err != nil || os.WriteFile(path, data, 0700) != nil {
		test.Fatal("helper")
	}
	digest := control.Digest(data)
	request := Request{1, []Item{{"ci", "pass", "ci-1"}}, []string{"review-record"}}
	if len(request.Local(test.Context(), path, digest, base)) != 1 {
		test.Fatal("isolated helper unavailable")
	}
	request.Items[0].Status = "invalid"
	if request.Local(test.Context(), path, digest, base) != nil {
		test.Fatal("invalid citation")
	}
	request.Items[0].Status = "wait"
	ctx, cancel := context.WithTimeout(test.Context(), 500*time.Millisecond)
	defer cancel()
	if request.Local(ctx, path, digest, base) != nil || ctx.Err() == nil {
		test.Fatal("timeout")
	}
}
