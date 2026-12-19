// Package secret holds secret references (spec §4): a backend and a location,
// such as env:DB_PASSWORD, file:keys/db.pass, vault:kv/db#password or
// sops:secrets.yaml#db.password. A reference is not a secret: it can be
// printed, logged and stored; the value it names is resolved by the engine
// only when it is sent to a field typed secret, and registered with the
// redactor at that moment.
package secret

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Backends lists the backends a reference may name: env and file are built
// in, vault (Vault and OpenBao) and sops are plugins.
var Backends = []string{"env", "file", "vault", "sops"}

// MaxFileSize caps a secret read from a file.
const MaxFileSize = 64 << 10

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Ref is a secret reference.
type Ref struct {
	Backend  string
	Location string
}

// Parse reads "backend:location".
func Parse(s string) (Ref, error) {
	backend, location, ok := strings.Cut(s, ":")
	if !ok || location == "" {
		return Ref{}, fmt.Errorf("secret reference %q: want backend:location, with backend one of %s", s, strings.Join(Backends, ", "))
	}
	r := Ref{Backend: backend, Location: location}
	switch backend {
	case "env":
		if !envName.MatchString(location) {
			return Ref{}, fmt.Errorf("secret reference %q: invalid environment variable name", s)
		}
	case "file":
		if strings.ContainsRune(location, 0) {
			return Ref{}, fmt.Errorf("secret reference %q: invalid path", s)
		}
	case "vault", "sops":
	default:
		return Ref{}, fmt.Errorf("secret reference %q: unknown backend %q (%s)", s, backend, strings.Join(Backends, ", "))
	}
	return r, nil
}

func (r Ref) String() string { return r.Backend + ":" + r.Location }

// MarshalJSON writes the reference, never a value, as {"secret": "backend:location"},
// so that it cannot be taken for a plain string.
func (r Ref) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]string{"secret": r.String()})
}

// Env reads environment variables; os.LookupEnv by default.
type Env func(name string) (string, bool)

// Resolver resolves references with the built-in backends. Paths of file
// references are relative to Root.
type Resolver struct {
	Root   string
	LookUp Env
}

// ErrPlugin says the backend is served by a plugin.
var ErrPlugin = errors.New("backend served by a plugin")

// Resolve returns the value r names. Values are never part of an error.
func (res Resolver) Resolve(_ context.Context, r Ref) ([]byte, error) {
	switch r.Backend {
	case "env":
		look := res.LookUp
		if look == nil {
			look = os.LookupEnv
		}
		v, ok := look(r.Location)
		if !ok {
			return nil, fmt.Errorf("secret %s: environment variable not set", r)
		}
		return []byte(v), nil
	case "file":
		path := r.Location
		if !filepath.IsAbs(path) {
			path = filepath.Join(res.Root, path)
		}
		f, err := os.Open(filepath.Clean(path))
		if err != nil {
			return nil, fmt.Errorf("secret %s: %w", r, err)
		}
		defer func() { _ = f.Close() }()
		b, err := io.ReadAll(io.LimitReader(f, MaxFileSize+1))
		if err != nil {
			return nil, fmt.Errorf("secret %s: %w", r, err)
		}
		if len(b) > MaxFileSize {
			return nil, fmt.Errorf("secret %s: larger than %d bytes", r, MaxFileSize)
		}
		return bytes.TrimSuffix(b, []byte("\n")), nil
	default:
		return nil, fmt.Errorf("secret %s: %w", r, ErrPlugin)
	}
}
