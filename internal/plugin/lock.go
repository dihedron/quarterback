package plugin

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/dihedron/sidera/internal/config"
	"github.com/dihedron/sidera/internal/std"
	"github.com/dihedron/sidera/pkg/semver"
)

// Lockfile pins the plugins of a project and marks its root.
const Lockfile = "sidera.lock"

// maxLock caps the lockfile.
const maxLock = 1 << 20

// Platform is the platform of this controller, as the lockfile names it.
var Platform = runtime.GOOS + "_" + runtime.GOARCH

var (
	namePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,62}$`)
	hashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

	// RepoPattern is HOST/OWNER/REPO of a module from Git: a lower-case host
	// with a dot and no port, and names that no shell or URL reads twice
	// (.specs/sidera-git-modules.md §2).
	RepoPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+/[A-Za-z0-9_][A-Za-z0-9._-]{0,99}/[A-Za-z0-9_][A-Za-z0-9._-]{0,99}$`)
	// RefPattern is a tag, a branch or a commit.
	RefPattern    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._/-]{0,127}$`)
	commitPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// CheckRef refuses a ref that Git would read as something else.
func CheckRef(ref string) error {
	if !RefPattern.MatchString(ref) || strings.Contains(ref, "..") || strings.Contains(ref, "//") || strings.HasSuffix(ref, "/") || strings.HasSuffix(ref, ".lock") || strings.HasSuffix(ref, ".") {
		return fmt.Errorf("invalid ref %q", ref)
	}
	return nil
}

// CheckRepo refuses what cannot name a repository.
func CheckRepo(repo string) error {
	if !RepoPattern.MatchString(repo) || strings.Contains(repo, "..") || strings.HasSuffix(repo, ".git") {
		return fmt.Errorf("invalid repository %q (HOST/OWNER/REPO)", repo)
	}
	return nil
}

// ModulePin is a module from Git in the lockfile: what its ref resolved to,
// and the hash of its files.
type ModulePin struct {
	Repo   string `json:"repo"`
	Ref    string `json:"ref"`
	Commit string `json:"commit"`
	SHA256 string `json:"sha256"`
}

// Pin is a plugin in the lockfile. The hashes are those of its binary, one
// per platform, so that controllers of different platforms share a project.
type Pin struct {
	Name    string            `json:"name"`
	Version string            `json:"version"`
	SHA256  map[string]string `json:"sha256"`
}

// Lock is the content of sidera.lock. An empty file pins nothing.
type Lock struct {
	Version int         `json:"version"`
	Plugins []Pin       `json:"plugins"`
	Modules []ModulePin `json:"modules,omitempty"`
}

// CheckName refuses names and versions that cannot name a plugin; both
// become parts of a path.
func CheckName(name, version string) error {
	if !namePattern.MatchString(name) {
		return fmt.Errorf("invalid plugin name %q (lower case letters, digits, - and _)", name)
	}
	if name == std.Name {
		return fmt.Errorf("plugin name %q is the embedded plugin's", name)
	}
	v, err := semver.ParseVersion(version)
	if err != nil {
		return fmt.Errorf("plugin %s: %w", name, err)
	}
	if v.String() != version {
		return fmt.Errorf("plugin %s: write version %q as %s", name, version, v)
	}
	return nil
}

// ParseLock reads a lockfile.
func ParseLock(src []byte) (*Lock, error) {
	l := &Lock{Version: 1}
	if len(bytes.TrimSpace(src)) == 0 {
		return l, nil
	}
	dec := json.NewDecoder(bytes.NewReader(src))
	dec.DisallowUnknownFields()
	if err := dec.Decode(l); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("more than one document")
	}
	if l.Version != 1 {
		return nil, fmt.Errorf("version %d is not supported (1 is)", l.Version)
	}
	for i, p := range l.Plugins {
		if err := CheckName(p.Name, p.Version); err != nil {
			return nil, err
		}
		if slices.ContainsFunc(l.Plugins[:i], func(q Pin) bool { return q.Name == p.Name }) {
			return nil, fmt.Errorf("plugin %s is pinned twice", p.Name)
		}
		for platform, h := range p.SHA256 {
			if !hashPattern.MatchString(h) {
				return nil, fmt.Errorf("plugin %s: %s: invalid SHA-256 %q", p.Name, platform, h)
			}
		}
	}
	for i, m := range l.Modules {
		if err := CheckRepo(m.Repo); err != nil {
			return nil, fmt.Errorf("module: %w", err)
		}
		if err := CheckRef(m.Ref); err != nil {
			return nil, fmt.Errorf("module %s: %w", m.Repo, err)
		}
		if !commitPattern.MatchString(m.Commit) || !hashPattern.MatchString(m.SHA256) {
			return nil, fmt.Errorf("module %s@%s: invalid commit or SHA-256", m.Repo, m.Ref)
		}
		if slices.ContainsFunc(l.Modules[:i], func(n ModulePin) bool { return n.Repo == m.Repo && n.Ref == m.Ref }) {
			return nil, fmt.Errorf("module %s@%s is pinned twice", m.Repo, m.Ref)
		}
	}
	return l, nil
}

// ReadLock reads the lockfile of the project at root; without one, nothing
// is pinned.
func ReadLock(root string) (*Lock, error) {
	f, err := os.Open(filepath.Join(root, Lockfile)) //nolint:gosec // the operator's project
	if errors.Is(err, fs.ErrNotExist) {
		return &Lock{Version: 1}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lockfile: %w", err)
	}
	defer func() { _ = f.Close() }()
	src, err := io.ReadAll(io.LimitReader(f, maxLock+1))
	if err != nil {
		return nil, fmt.Errorf("lockfile: %w", err)
	}
	if len(src) > maxLock {
		return nil, fmt.Errorf("%s: larger than %d bytes", Lockfile, maxLock)
	}
	l, err := ParseLock(src)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Lockfile, err)
	}
	return l, nil
}

// Write replaces the lockfile of the project at root, atomically.
func (l *Lock) Write(root string) error {
	slices.SortFunc(l.Plugins, func(a, b Pin) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(l.Modules, func(a, b ModulePin) int {
		return cmp.Or(strings.Compare(a.Repo, b.Repo), strings.Compare(a.Ref, b.Ref))
	})
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return fmt.Errorf("lockfile: %w", err)
	}
	if err := writeFile(filepath.Join(root, Lockfile), bytes.NewReader(append(b, '\n')), 0o644); err != nil {
		return fmt.Errorf("lockfile: %w", err)
	}
	return nil
}

// Module returns the pin of repo at ref, nil if there is none.
func (l *Lock) Module(repo, ref string) *ModulePin {
	for i := range l.Modules {
		if l.Modules[i].Repo == repo && l.Modules[i].Ref == ref {
			return &l.Modules[i]
		}
	}
	return nil
}

// Find returns the pin of a plugin, nil if there is none.
func (l *Lock) Find(name string) *Pin {
	for i := range l.Plugins {
		if l.Plugins[i].Name == name {
			return &l.Plugins[i]
		}
	}
	return nil
}

// Set pins a plugin for this platform. Another version replaces the pin,
// the hashes of the other platforms included: they are of the old version.
func (l *Lock) Set(name, version, hash string) {
	p := l.Find(name)
	if p == nil {
		l.Plugins = append(l.Plugins, Pin{Name: name})
		p = &l.Plugins[len(l.Plugins)-1]
	}
	if p.Version != version || p.SHA256 == nil {
		p.Version, p.SHA256 = version, map[string]string{}
	}
	p.SHA256[Platform] = hash
}

// writeFile writes a file next to path and renames it, so that path is
// never half written.
func writeFile(path string, r io.Reader, mode fs.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }() // gone once renamed
	_, err = io.Copy(f, r)
	if err = errors.Join(err, f.Chmod(mode), f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Root is the project root of dir: the nearest directory, from dir up, that
// holds sidera.lock or sidera.yaml; without one, dir itself.
func Root(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for d := dir; ; {
		for _, f := range []string{Lockfile, config.File} {
			if _, err := os.Stat(filepath.Join(d, f)); err == nil {
				return d, nil
			}
		}
		up := filepath.Dir(d)
		if up == d {
			return dir, nil
		}
		d = up
	}
}

// DataDir is where plugins are installed: $XDG_DATA_HOME/sidera/plugins.
func DataDir() (string, error) {
	if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "sidera", "plugins"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("plugin directory: %w", err)
	}
	return filepath.Join(home, ".local", "share", "sidera", "plugins"), nil
}

// Binary is the path of an installed plugin for this platform.
func Binary(dataDir, name, version string) string {
	file := "sidera-plugin-" + name
	if runtime.GOOS == "windows" {
		file += ".exe"
	}
	return filepath.Join(dataDir, name, version, Platform, file)
}

// Hash is the SHA-256 of a file, in hex.
func Hash(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // a plugin binary, chosen by the operator
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
