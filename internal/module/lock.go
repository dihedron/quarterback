package module

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dihedron/sidera/internal/config"
	"github.com/dihedron/sidera/internal/lang"
	"github.com/dihedron/sidera/internal/plugin"
	"github.com/dihedron/sidera/pkg/semver"
)

// Open makes the store of the project at root, from its lockfile and its
// configuration.
func Open(root string, cfg *config.Config, offline bool, log *slog.Logger) (*Store, error) {
	l, err := plugin.ReadLock(root)
	if err != nil {
		return nil, err
	}
	return &Store{Root: root, Lock: l, Offline: offline, Fetcher: &Git{URLs: cfg.Modules.URLs, Timeout: cfg.Modules.Timeout, Log: log}}, nil
}

// Git is the loader's callback (lang.LoaderOptions.Git).
func (s *Store) Git(ctx context.Context) func(repo, ref string) (string, error) {
	return func(repo, ref string) (string, error) { return s.Dir(ctx, repo, ref) }
}

// LockOptions are the flags of module lock (.specs/sidera-git-modules.md §6).
type LockOptions struct {
	Update bool     // resolve the refs again
	Repos  []string // of these repositories only; all if empty
	Prune  bool     // drop the pins no label uses
	// Versions are the project's plugins, which the ranges the modules
	// declare are compared with (.specs/sidera-versions.md §4): a pin that
	// does not fit is not written. Without PluginOf, no plugin is looked for.
	Versions lang.Versions
	Out      io.Writer // the changes
	Warn     io.Writer // branches, missing plugins
}

// loaded is a module from Git, and whether another repository, or the project,
// loads it.
type loaded struct {
	lang.GitLabel
	other bool
}

// Relock pins the (repo, ref) pairs the project's @git// labels name, and
// those of the modules they load, then writes sidera.lock if a pin changed.
func (s *Store) Relock(ctx context.Context, o LockOptions) error {
	for _, r := range o.Repos {
		if err := lang.CheckRepo(r); err != nil {
			return err
		}
	}
	o.Versions.Locking = true
	// said once nothing is refused: a pin that does not fit is not made
	var said bytes.Buffer
	out := o.Out
	o.Out = &said
	queue, misfits, err := s.scan(o.Versions)
	if err != nil {
		return err
	}
	changed := false
	used := map[string]bool{} // repo@ref
	seen := map[loaded]bool{}
	needs := map[string]bool{} // namespace -> reported
	for len(queue) > 0 {
		it := queue[0]
		gl := it.GitLabel
		queue = queue[1:]
		if seen[it] {
			continue
		}
		seen[it] = true
		pair := gl.Repo + "@" + gl.Ref
		if !used[pair] {
			used[pair] = true
			c, err := s.pin(ctx, gl, o)
			if err != nil {
				return err
			}
			changed = changed || c
		}
		dir, err := s.Dir(ctx, gl.Repo, gl.Ref)
		if err != nil {
			return err
		}
		src, err := s.read(path.Join(dir, gl.Path))
		if err != nil {
			return fmt.Errorf("%s: %w", gl, err)
		}
		loads, err := lang.Loads(gl.String(), src)
		if err != nil {
			return err
		}
		misfits = lang.JoinIncompatible(misfits, o.Versions.Check(gl.String(), src, it.other))
		for _, m := range loads {
			switch {
			case strings.HasPrefix(m, "//"):
				j, err := gl.Join(strings.TrimPrefix(m, "//"))
				if err != nil {
					return fmt.Errorf("%s: load %q: %w", gl, m, err)
				}
				queue = append(queue, loaded{j, false})
			case strings.HasPrefix(m, lang.GitPrefix):
				j, err := lang.ParseGit(m)
				if err != nil {
					return fmt.Errorf("%s: %w", gl, err)
				}
				queue = append(queue, loaded{j, j.Repo != gl.Repo})
			case strings.HasPrefix(m, "@op//"):
				ns := strings.TrimPrefix(m, "@op//")
				if o.Versions.PluginOf != nil && o.Versions.PluginOf(ns) == "" && !needs[ns] {
					needs[ns] = true
					_, _ = fmt.Fprintf(o.Warn, "%s:%s needs @op//%s: sidera plugin install %s@VERSION\n", gl.Repo, gl.Path, ns, ns)
				}
			}
		}
	}
	for _, r := range o.Repos {
		if !slices.ContainsFunc(s.Lock.Modules, func(p plugin.ModulePin) bool { return p.Repo == r }) {
			return fmt.Errorf("%s: no label of the project loads it", r)
		}
	}
	if o.Prune {
		kept := s.Lock.Modules[:0]
		for _, p := range s.Lock.Modules {
			if used[p.Repo+"@"+p.Ref] {
				kept = append(kept, p)
				continue
			}
			changed = true
			_, _ = fmt.Fprintf(o.Out, "unpinned %s %s\n", p.Repo, p.Ref)
		}
		s.Lock.Modules = kept
	}
	if misfits != nil {
		return misfits
	}
	if _, err := out.Write(said.Bytes()); err != nil || !changed {
		return err
	}
	return s.Lock.Write(s.Root)
}

// pin pins gl's pair if it is not pinned, or again if asked to.
func (s *Store) pin(ctx context.Context, gl lang.GitLabel, o LockOptions) (bool, error) {
	old := s.Lock.Module(gl.Repo, gl.Ref)
	if old != nil && (!o.Update || len(o.Repos) > 0 && !slices.Contains(o.Repos, gl.Repo)) {
		return false, nil
	}
	p, branch, err := s.Pin(ctx, gl.Repo, gl.Ref)
	if err != nil {
		return false, err
	}
	if branch {
		_, _ = fmt.Fprintf(o.Warn, "warning: %s@%s is a branch, and what it names moves: pin a tag\n", gl.Repo, gl.Ref)
	} else if _, err := semver.ParseVersion(gl.Ref); err != nil {
		_, _ = fmt.Fprintf(o.Warn, "warning: %s@%s is not a version: the ranges of versions do not apply to it\n", gl.Repo, gl.Ref)
	}
	switch {
	case old == nil:
		s.Lock.Modules = append(s.Lock.Modules, p)
		_, _ = fmt.Fprintf(o.Out, "pinned %s %s %s\n", p.Repo, p.Ref, short(p.Commit))
	case *old != p:
		_, _ = fmt.Fprintf(o.Out, "%s %s: %s -> %s\n", p.Repo, p.Ref, short(old.Commit), short(p.Commit))
		*old = p
	default:
		return false, nil
	}
	return true, nil
}

// scan lists the @git// labels of the project's .star files, outside its
// dot directories and vendor/, and compares what the files declare with v.
func (s *Store) scan(v lang.Versions) (out []loaded, misfits, err error) {
	root, err := os.OpenRoot(s.Root)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = root.Close() }()
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name != "." && (strings.HasPrefix(d.Name(), ".") || name == "vendor") {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(name, ".star") {
			return nil
		}
		src, err := s.read(name)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		loads, err := lang.Loads(name, src)
		if err != nil {
			return err
		}
		misfits = lang.JoinIncompatible(misfits, v.Check(name, src, false))
		for _, m := range loads {
			if strings.HasPrefix(m, lang.GitPrefix) {
				gl, err := lang.ParseGit(m)
				if err != nil {
					return fmt.Errorf("%s: %w", name, err)
				}
				out = append(out, loaded{gl, true})
			}
		}
		return nil
	})
	return out, misfits, err
}

// read reads a project file, at most lang.MaxModuleSize bytes.
func (s *Store) read(rel string) ([]byte, error) {
	root, err := os.OpenRoot(s.Root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(filepath.FromSlash(rel))
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	src, err := io.ReadAll(io.LimitReader(f, lang.MaxModuleSize+1))
	if err != nil {
		return nil, err
	}
	if len(src) > lang.MaxModuleSize {
		return nil, fmt.Errorf("larger than %d bytes", lang.MaxModuleSize)
	}
	return src, nil
}

// Prune removes the vendored copies the lock does not pin, and says which.
func (s *Store) Prune(out io.Writer) error {
	keep := map[string]bool{}
	for _, p := range s.Lock.Modules {
		keep[Rel(VendorDir, p)] = true
	}
	base := filepath.Join(s.Root, filepath.FromSlash(VendorDir))
	dirs, err := filepath.Glob(filepath.Join(base, "*", "*", "*@*"))
	if err != nil {
		return err
	}
	for _, d := range dirs {
		rel, err := filepath.Rel(s.Root, d)
		if err != nil {
			return err
		}
		if rel = filepath.ToSlash(rel); keep[rel] {
			continue
		}
		if err := os.RemoveAll(d); err != nil {
			return fmt.Errorf("vendor: %w", err)
		}
		_, _ = fmt.Fprintf(out, "removed %s\n", rel)
	}
	return nil
}
