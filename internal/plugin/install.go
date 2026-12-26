package plugin

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/dihedron/sidera/internal/lang"
)

// Install copies the binary in file to the plugin directory as name version
// for this platform, starts it once to check that it is what it is said to
// be, and pins it in the lockfile of the project.
func Install(ctx context.Context, o Options, name, version, file string) error {
	if err := CheckName(name, version); err != nil {
		return err
	}
	lock, err := ReadLock(o.Root)
	if err != nil {
		return err
	}
	path := Binary(o.DataDir, name, version)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("plugin %s: %w", name, err)
	}
	src, err := os.Open(file) //nolint:gosec // the operator names the file
	if err != nil {
		return fmt.Errorf("plugin %s: %w", name, err)
	}
	defer func() { _ = src.Close() }()
	// What is there may be pinned by other projects: never replaced by
	// something else.
	want, err := Hash(file)
	if err != nil {
		return fmt.Errorf("plugin %s: %w", name, err)
	}
	have, err := Hash(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if err := writeFile(path, src, 0o700); err != nil {
			return fmt.Errorf("plugin %s: %w", name, err)
		}
	case err != nil:
		return fmt.Errorf("plugin %s: %w", name, err)
	case have != want:
		return fmt.Errorf("plugin %s %s: another binary is installed under this version; remove %s to replace it", name, version, path)
	}
	if err := try(ctx, o, Pin{Name: name, Version: version, SHA256: map[string]string{Platform: want}}); err != nil {
		if have == "" {
			err = errors.Join(err, os.Remove(path))
		}
		return err
	}
	lock.Set(name, version, want)
	return lock.Write(o.Root)
}

// try starts a plugin, checks its manifest and stops it.
func try(ctx context.Context, o Options, pin Pin) error {
	o.Manifests = true // a plugin may need settings that nobody wrote yet
	p, err := start(ctx, pin, o)
	if err != nil {
		return err
	}
	defer p.close()
	if err := p.fits(); err != nil {
		return err
	}
	_, err = lang.NewRegistry(p)
	return err
}

// Relock pins installed plugins for this platform and returns what it
// pinned. Given names and versions, it pins those, whatever the lockfile
// held; without any, it completes the pins that lack this platform.
func Relock(ctx context.Context, o Options, named []Pin) ([]Pin, error) {
	lock, err := ReadLock(o.Root)
	if err != nil {
		return nil, err
	}
	if len(named) == 0 {
		for _, p := range lock.Plugins {
			if p.SHA256[Platform] == "" {
				named = append(named, p)
			}
		}
	}
	var done []Pin
	for _, n := range named {
		if err := CheckName(n.Name, n.Version); err != nil {
			return nil, err
		}
		h, err := Hash(Binary(o.DataDir, n.Name, n.Version))
		if err != nil {
			return nil, fmt.Errorf("plugin %s %s is not installed: %w", n.Name, n.Version, err)
		}
		pin := Pin{Name: n.Name, Version: n.Version, SHA256: map[string]string{Platform: h}}
		if err := try(ctx, o, pin); err != nil {
			return nil, err
		}
		lock.Set(n.Name, n.Version, h)
		done = append(done, pin)
	}
	if len(done) == 0 {
		return nil, nil
	}
	return done, lock.Write(o.Root)
}

// Status is the state of a pinned plugin on this controller.
type Status struct {
	Name, Version, State string
}

// Statuses compares the lockfile with what is installed, starting nothing.
func Statuses(o Options) ([]Status, error) {
	lock, err := ReadLock(o.Root)
	if err != nil {
		return nil, err
	}
	out := make([]Status, len(lock.Plugins))
	for i, p := range lock.Plugins {
		out[i] = Status{Name: p.Name, Version: p.Version, State: "ok"}
		h, err := Hash(Binary(o.DataDir, p.Name, p.Version))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			out[i].State = "not installed"
		case err != nil:
			return nil, fmt.Errorf("plugin %s: %w", p.Name, err)
		case p.SHA256[Platform] == "":
			out[i].State = "not pinned for " + Platform
		case p.SHA256[Platform] != h:
			out[i].State = "does not match the lockfile"
		}
	}
	return out, nil
}
