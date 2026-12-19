package secret

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	for in, want := range map[string]Ref{
		"env:DB_PASSWORD":           {"env", "DB_PASSWORD"},
		"file:keys/db.pass":         {"file", "keys/db.pass"},
		"vault:kv/db#password":      {"vault", "kv/db#password"},
		"sops:secrets.yaml#db.pass": {"sops", "secrets.yaml#db.pass"},
		"vault:kv/a:b":              {"vault", "kv/a:b"},
	} {
		r, err := Parse(in)
		if err != nil || r != want || r.String() != in {
			t.Fatalf("Parse(%q) = %+v, %v", in, r, err)
		}
	}
	for in, want := range map[string]string{
		"":            "want backend:location",
		"env":         "want backend:location",
		"env:":        "want backend:location",
		"env:1X":      "invalid environment variable name",
		"file:a\x00b": "invalid path",
		"aws:x":       "unknown backend",
	} {
		if _, err := Parse(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("Parse(%q) err = %v, want %q", in, err, want)
		}
	}
}

func TestResolve(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pass"), []byte("s3cr3t\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "big"), make([]byte, MaxFileSize+1), 0o600); err != nil {
		t.Fatal(err)
	}
	res := Resolver{Root: dir, LookUp: func(n string) (string, bool) { return "v-" + n, n == "SET" }}
	ctx := context.Background()
	for ref, want := range map[string]string{
		"env:SET":                            "v-SET",
		"file:pass":                          "s3cr3t",
		"file:" + filepath.Join(dir, "pass"): "s3cr3t",
	} {
		r, _ := Parse(ref)
		v, err := res.Resolve(ctx, r)
		if err != nil || string(v) != want {
			t.Fatalf("Resolve(%s) = %q, %v", ref, v, err)
		}
	}
	for ref, want := range map[string]string{
		"env:UNSET":    "not set",
		"file:big":     "larger than",
	} {
		r, _ := Parse(ref)
		if _, err := res.Resolve(ctx, r); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("Resolve(%s) err = %v, want %q", ref, err, want)
		}
	}
	for _, ref := range []string{"file:missing", "file:."} {
		r, _ := Parse(ref)
		if _, err := res.Resolve(ctx, r); err == nil || !strings.HasPrefix(err.Error(), "secret "+ref+": ") {
			t.Fatalf("Resolve(%s) err = %v", ref, err)
		}
	}
	r, _ := Parse("vault:kv/x")
	if _, err := res.Resolve(ctx, r); !errors.Is(err, ErrPlugin) {
		t.Fatalf("vault: %v", err)
	}
	t.Setenv("QB_SECRET_TEST", "x")
	r, _ = Parse("env:QB_SECRET_TEST")
	if v, err := (Resolver{}).Resolve(ctx, r); err != nil || string(v) != "x" {
		t.Fatalf("os env: %q, %v", v, err)
	}
}
