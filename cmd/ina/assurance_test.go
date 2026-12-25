package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestInstalledAssuranceTools(t *testing.T) {
	for _, test := range []struct {
		args []string
		want string
	}{
		{[]string{"readiness", "demo"}, "SOC 2"},
		{[]string{"evidence", "-input", "../../internal/buyer/testdata/complete.json"}, "Preloop evidence by buyer question"},
		{[]string{"catalog"}, "IAM-01"},
	} {
		var out bytes.Buffer
		if run(test.args, nil, &out) != 0 || !bytes.Contains(out.Bytes(), []byte(test.want)) {
			t.Fatal(test.args)
		}
		if test.args[0] == "catalog" {
			var c struct{ Controls []json.RawMessage }
			if json.Unmarshal(out.Bytes(), &c) != nil || len(c.Controls) != 56 {
				t.Fatal("catalog incomplete")
			}
		}
	}
}
