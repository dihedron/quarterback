package lang

import (
	"cmp"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
)

// MaxModuleSize caps the source of one module.
const MaxModuleSize = 4 << 20

//go:embed std/*.star
var stdFS embed.FS

// StdFS is the standard library embedded in the binary (@std//).
func StdFS() fs.FS {
	sub, _ := fs.Sub(stdFS, "std") // a constant path that exists
	return sub
}

// fileOptions are the dialect of every module (spec §3): no while, no
// recursion, no reassigned globals; set() and top-level if/for allowed.
var fileOptions = &syntax.FileOptions{Set: true, TopLevelControl: true}

// Ops resolves an operation namespace for load("@op//ns", ...): the names it
// exports. Registry.Ops implements it.
type Ops func(namespace string) (starlark.StringDict, error)

// LoaderOptions configure a Loader.
type LoaderOptions struct {
	// Root is the project root: // paths resolve under it, and nothing
	// outside it can be loaded.
	Root string
	// Std defaults to StdFS().
	Std fs.FS
	// Ops resolves @op// loads; nil means no namespace is available.
	Ops Ops
	// MaxSteps is the step budget of each module's top level.
	MaxSteps uint64
	// Print receives print() at load time; nil discards it.
	Print func(label, msg string)
}

// Loader compiles and executes modules, each once, and freezes their
// globals. It is not safe for concurrent use: modules load before the course
// runs.
type Loader struct {
	opts  LoaderOptions
	root  *os.Root
	dir   string
	cache map[string]*module
	stack []string
	order []string
}

type module struct {
	globals starlark.StringDict
	err     error
}

// NewLoader opens the project root.
func NewLoader(o LoaderOptions) (*Loader, error) {
	dir, err := filepath.Abs(o.Root)
	if err != nil {
		return nil, fmt.Errorf("project root %s: %w", o.Root, err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("project root: %w", err)
	}
	if o.Std == nil {
		o.Std = StdFS()
	}
	if o.MaxSteps == 0 {
		o.MaxSteps = DefaultMaxSteps
	}
	return &Loader{opts: o, root: root, dir: dir, cache: map[string]*module{}}, nil
}

// Close releases the project root.
func (l *Loader) Close() error { return l.root.Close() }

// Dir is the absolute project root.
func (l *Loader) Dir() string { return l.dir }

// Modules lists the labels loaded so far, in the order they finished.
func (l *Loader) Modules() []string { return append([]string(nil), l.order...) }

// Label turns a path on disk into the label of a project module.
func (l *Loader) Label(file string) (string, error) {
	abs, err := filepath.Abs(file)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(l.dir, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%s is outside the project root %s", file, l.dir)
	}
	return "//" + filepath.ToSlash(rel), nil
}

// Load returns the frozen globals of the module with label.
func (l *Loader) Load(label string) (starlark.StringDict, error) {
	if m, ok := l.cache[label]; ok {
		if m == nil {
			return nil, fmt.Errorf("load cycle: %s -> %s", strings.Join(l.stack, " -> "), label)
		}
		return m.globals, m.err
	}
	l.cache[label] = nil
	l.stack = append(l.stack, label)
	g, err := l.load(label)
	l.stack = l.stack[:len(l.stack)-1]
	l.cache[label] = &module{globals: g, err: err}
	if err == nil {
		l.order = append(l.order, label)
	}
	return g, err
}

func (l *Loader) load(label string) (starlark.StringDict, error) {
	switch {
	case strings.HasPrefix(label, "@op//"):
		ns := strings.TrimPrefix(label, "@op//")
		if !identifier(ns) {
			return nil, fmt.Errorf("load %q: invalid operation namespace", label)
		}
		if l.opts.Ops == nil {
			return nil, fmt.Errorf("load %q: no plugin provides the operation namespace %q", label, ns)
		}
		g, err := l.opts.Ops(ns)
		if err != nil {
			return nil, fmt.Errorf("load %q: %w", label, err)
		}
		g.Freeze()
		return g, nil
	case strings.HasPrefix(label, "@git//"):
		return nil, fmt.Errorf("load %q: Git modules need a lockfile made by \"sidera module lock\", which is not available yet", label)
	case strings.HasPrefix(label, "@std//"):
		rel, err := modulePath(label, "@std//")
		if err != nil {
			return nil, err
		}
		src, err := fs.ReadFile(l.opts.Std, rel)
		if err != nil {
			return nil, fmt.Errorf("load %q: no such module in the standard library", label)
		}
		return l.exec(label, label, src)
	case strings.HasPrefix(label, "//"):
		rel, err := modulePath(label, "//")
		if err != nil {
			return nil, err
		}
		src, err := l.read(rel)
		if err != nil {
			return nil, fmt.Errorf("load %q: %w", label, err)
		}
		return l.exec(label, rel, src)
	}
	return nil, fmt.Errorf("load %q: a module is //path from the project root, @std//path, @op//namespace or @git//host/repo:path@ref", label)
}

func modulePath(label, prefix string) (string, error) {
	rel := strings.TrimPrefix(label, prefix)
	if rel == "" || strings.ContainsAny(rel, "\\\x00") || path.Clean(rel) != rel || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "../") || rel == ".." {
		return "", fmt.Errorf("load %q: invalid path", label)
	}
	if !strings.HasSuffix(rel, ".star") {
		return "", fmt.Errorf("load %q: modules end in .star", label)
	}
	return rel, nil
}

func (l *Loader) read(rel string) ([]byte, error) {
	f, err := l.root.Open(rel)
	if err != nil {
		var pe *fs.PathError
		if errors.As(err, &pe) {
			return nil, pe.Err
		}
		return nil, err
	}
	defer func() { _ = f.Close() }()
	src, err := io.ReadAll(io.LimitReader(f, MaxModuleSize+1))
	if err != nil {
		return nil, err
	}
	if len(src) > MaxModuleSize {
		return nil, fmt.Errorf("larger than %d bytes", MaxModuleSize)
	}
	return src, nil
}

// exec runs a module's top level in its own thread, with its own budget.
func (l *Loader) exec(label, filename string, src []byte) (starlark.StringDict, error) {
	thr := &starlark.Thread{
		Name: "load " + label,
		Load: func(_ *starlark.Thread, module string) (starlark.StringDict, error) { return l.Load(module) },
		Print: func(_ *starlark.Thread, msg string) {
			if l.opts.Print != nil {
				l.opts.Print(label, msg)
			}
		},
	}
	thr.SetMaxExecutionSteps(l.opts.MaxSteps)
	g, err := starlark.ExecFileOptions(fileOptions, thr, filename, src, predeclared(label))
	if err != nil {
		return nil, located(err)
	}
	g.Freeze()
	return g, nil
}

// predeclared are the names a module starts with: test files also get mock
// and assert (.specs/sidera-course-test.md §2).
func predeclared(label string) starlark.StringDict {
	d := programBuiltins()
	if strings.HasSuffix(label, "_test.star") {
		d["mock"], d["assert"] = mockModule(), assertModule()
	}
	return d
}

// Tests lists the tests of a test file: its top-level functions named test_*
// of one parameter, in the order of the file.
func Tests(l *Loader, file string) ([]string, error) {
	label, err := l.Label(file)
	if err != nil {
		return nil, err
	}
	if !strings.HasSuffix(label, "_test.star") {
		return nil, fmt.Errorf("%s: a test file ends in _test.star", label)
	}
	g, err := l.Load(label)
	if err != nil {
		return nil, err
	}
	var fns []*starlark.Function
	for name, v := range g {
		if fn, ok := v.(*starlark.Function); ok && strings.HasPrefix(name, "test_") && fn.NumParams() == 1 && fn.Name() == name {
			fns = append(fns, fn)
		}
	}
	slices.SortFunc(fns, func(a, b *starlark.Function) int { return cmp.Compare(a.Position().Line, b.Position().Line) })
	names := make([]string, len(fns))
	for i, fn := range fns {
		names[i] = fn.Name()
	}
	return names, nil
}
