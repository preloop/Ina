package control

import (
	"os"
	"testing"
	"time"
)

func TestFixtures(test *testing.T) {
	var rules []Rule
	for _, id := range IDs {
		rules = append(rules, Rule{id, true, "supply record"})
	}
	for name, want := range map[string][3]int{"clean": {5, 0, 0}, "incomplete": {0, 0, 5}, "contradictory": {0, 1, 4}} {
		root, err := os.OpenRoot("../../testdata/" + name)
		if err != nil {
			test.Fatal(err)
		}
		defer root.Close()
		results, ok := Evaluate(root, rules, time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC), nil)
		got := Count(results, ok)
		if !ok || [3]int{got.Passed, got.Failed, got.Unknown} != want {
			test.Fatal(name, got)
		}
	}
	if Count([]Result{{Status: "excluded"}}, true).Verified != "no score" {
		test.Fatal("empty score")
	}
}
