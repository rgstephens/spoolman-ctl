package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goodPlan = `{"version":1,"orders":[{"source":"amazon","order_number":"112-0000000-0000000","order_date":"2026-11-11",
 "items":[{"title":"SUNLU PLA+","brand":"SUNLU","material":"PLA+","colors":[{"name":"Black"}]}]}]}`

func writePlanFile(t *testing.T, body string) string {
	p := filepath.Join(t.TempDir(), "plan.json")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// decodeOne checks stdout holds exactly one JSON object and returns it.
func decodeOne(t *testing.T, out string) map[string]any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(out))
	var v map[string]any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		t.Fatalf("stdout has more than one JSON value:\n%s", out)
	}
	return v
}

func TestJSONErrors(t *testing.T) {
	t.Setenv("SPOOLMAN_URL", "")
	bad := writePlanFile(t, strings.Replace(goodPlan, `"112-0000000-0000000"`, "null", 1))
	good := writePlanFile(t, goodPlan)
	cases := []struct {
		name   string
		args   []string
		code   int
		status string
		errHas string
	}{
		{"unknown flag", []string{"import", "--json", "--bogus"}, ExitUsage, "usage_error", "unknown flag"},
		{"no input", []string{"import", "--json"}, ExitUsage, "usage_error", "--plan"},
		{"invalid plan", []string{"import", "--plan", bad, "--json"}, ExitUsage, "usage_error", "order_number"},
		{"no spoolman url", []string{"import", "--plan", good, "--json"}, ExitUsage, "usage_error", "Spoolman URL"},
		{"spoolman down", []string{"import", "--plan", good, "--json", "--spoolman-url", "http://127.0.0.1:1"}, ExitError, "error", "connection refused"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var out, errb bytes.Buffer
			if code := execute(c.args, &out, &errb); code != c.code {
				t.Fatalf("exit %d, want %d (stderr %s)", code, c.code, errb.String())
			}
			v := decodeOne(t, out.String())
			if v["status"] != c.status || !strings.Contains(v["error"].(string), c.errHas) {
				t.Fatalf("got %v, want status %q and error containing %q", v, c.status, c.errHas)
			}
			if !strings.Contains(errb.String(), c.errHas) {
				t.Errorf("stderr should still carry the message: %q", errb.String())
			}
		})
	}
}

func TestNoJSONWithoutFlag(t *testing.T) {
	var out, errb bytes.Buffer
	if code := execute([]string{"import", "--bogus"}, &out, &errb); code != ExitUsage || out.Len() != 0 {
		t.Fatalf("exit %d, stdout %q", code, out.String())
	}
}
