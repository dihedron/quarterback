// Package module is the module object of the command line
// (.specs/sidera-git-modules.md §6): sidera module lock | vendor | list.
package module

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"github.com/dihedron/sidera/internal/config"
	"github.com/dihedron/sidera/internal/exitcode"
	"github.com/dihedron/sidera/internal/module"
	"github.com/dihedron/sidera/internal/plugin"
)

// Stdout and Stderr are where the commands print; tests replace them.
var (
	Stdout io.Writer = os.Stdout
	Stderr io.Writer = os.Stderr
)

// Module groups the verbs on modules from Git.
type Module struct {
	Lock   Lock   `command:"lock" description:"Pin in sidera.lock the modules from Git that the project loads"`
	Vendor Vendor `command:"vendor" description:"Copy the pinned modules into vendor/modules, for offline runs"`
	List   List   `command:"list" description:"List the pinned modules and whether their files are here and match"`
}

// open makes the store of the project of the current directory.
func open(offline bool) (*module.Store, error) {
	root, err := plugin.Root(".")
	if err != nil {
		return nil, exitcode.With(exitcode.Usage, err)
	}
	cfg, err := config.Load(root)
	if err != nil {
		return nil, exitcode.With(exitcode.Usage, err)
	}
	s, err := module.Open(root, cfg, offline, nil)
	if err == nil {
		hook(s)
	}
	return s, err
}

// hook lets tests serve repositories from file:// URLs.
var hook = func(*module.Store) {}

// Lock pins modules.
type Lock struct {
	Update bool `long:"update" description:"Resolve the refs again and replace their pins: of the repositories named, or of all"`
	Prune  bool `long:"prune" description:"Remove the pins that no label uses any more"`
	Args   struct {
		Repos []string `positional-arg-name:"REPO" description:"HOST/OWNER/REPO to update (with --update)"`
	} `positional-args:"yes"`
}

// Execute pins what is not pinned, and what the flags ask for.
func (c *Lock) Execute([]string) error {
	if len(c.Args.Repos) > 0 && !c.Update {
		return exitcode.With(exitcode.Usage, errors.New("repositories are named with --update only"))
	}
	s, err := open(false)
	if err != nil {
		return err
	}
	ctx := context.Background()
	plugins, err := plugin.Open(ctx, plugin.Options{Root: s.Root, Manifests: true})
	if err != nil {
		return exitcode.With(exitcode.Usage, err)
	}
	defer plugins.Close()
	return s.Relock(ctx, module.LockOptions{
		Update: c.Update, Repos: c.Args.Repos, Prune: c.Prune, Out: Stdout, Warn: Stderr,
		Provides: func(ns string) bool { _, err := plugins.Ops(ns); return err == nil },
	})
}

// Vendor copies the pinned modules into the project.
type Vendor struct {
	Prune bool `long:"prune" description:"Remove the vendored copies that sidera.lock no longer pins"`
}

// Execute vendors every pin.
func (c *Vendor) Execute([]string) error {
	s, err := open(false)
	if err != nil {
		return err
	}
	for _, p := range s.Lock.Modules {
		if err := s.Vendor(context.Background(), p); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(Stdout, "vendored %s %s in %s\n", p.Repo, p.Ref, module.Rel(module.VendorDir, p)); err != nil {
			return err
		}
	}
	if c.Prune {
		return s.Prune(Stdout)
	}
	return nil
}

// List shows the pins.
type List struct{}

// Execute prints one row per pin.
func (c *List) Execute([]string) error {
	s, err := open(true)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(Stdout, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "REPO\tREF\tCOMMIT\tSTATE")
	for _, p := range s.Lock.Modules {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", p.Repo, p.Ref, p.Commit[:12], s.State(p))
	}
	return w.Flush()
}
