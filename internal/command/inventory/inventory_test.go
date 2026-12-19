package inventory

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dihedron/quarterback/internal/exitcode"
)

const src = `
group("web", vars = {"env": "prod", "port": 80})
host("web-01", address = "10.0.0.1", user = "qb", become = "sudo", groups = ["web"], vars = {"port": 8080})
host("db-01", port = 2222, vars = {"pw": secret("env:PW")})
`

func setup(t *testing.T) (string, *bytes.Buffer) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "inventory.star"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	old := Stdout
	Stdout = &out
	t.Cleanup(func() { Stdout = old })
	return filepath.Join(dir, "inventory.star"), &out
}

func TestShow(t *testing.T) {
	file, out := setup(t)
	c := &Show{Inventory: []string{file}, Output: "plain"}
	if err := c.Execute(nil); err != nil {
		t.Fatal(err)
	}
	want := `2 hosts, groups: web

web-01 10.0.0.1 port 22 user qb become sudo groups web
  env  = "prod"  (group web)
  port = 8080  (host web-01)

db-01 port 2222
  pw = {"secret":"env:PW"}  (host db-01)
`
	if out.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}

	out.Reset()
	c.Args.Host = "db-01"
	if err := c.Execute(nil); err != nil || !strings.HasPrefix(out.String(), "db-01 port 2222\n") {
		t.Fatalf("one host: %v\n%s", err, out)
	}

	out.Reset()
	c.Args.Host, c.Limit, c.Output = "", "group:web", "json"
	if err := c.Execute(nil); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Groups []string         `json:"groups"`
		Limit  string           `json:"limit"`
		Hosts  []map[string]any `json:"hosts"`
	}
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil || doc.Limit != "group:web" || len(doc.Hosts) != 1 {
		t.Fatalf("json %s, %v", out, err)
	}

	out.Reset()
	c.Output = "plain"
	if err := c.Execute(nil); err != nil || !strings.Contains(out.String(), "limited to group:web") {
		t.Fatalf("limited: %v\n%s", err, out)
	}
}

func TestShowErrors(t *testing.T) {
	file, _ := setup(t)
	c := &Show{Inventory: []string{file}, Output: "plain"}
	c.Args.Host = "nope"
	if err := c.Execute(nil); exitcode.Of(err) != exitcode.Failed || !strings.Contains(err.Error(), `no host "nope" in inventory.star`) {
		t.Fatalf("missing host: %v", err)
	}
	c.Args.Host, c.Limit = "", "("
	if err := c.Execute(nil); exitcode.Of(err) != exitcode.Usage {
		t.Fatalf("bad limit: %v", err)
	}
	c.Limit, c.Inventory = "", []string{filepath.Join(t.TempDir(), "missing.star")}
	if err := c.Execute(nil); exitcode.Of(err) != exitcode.Usage {
		t.Fatalf("missing file: %v", err)
	}
	// Without -i, inventory.star in the current directory.
	t.Chdir(filepath.Dir(file))
	c.Inventory = nil
	if err := c.Execute(nil); err != nil {
		t.Fatal(err)
	}
}
