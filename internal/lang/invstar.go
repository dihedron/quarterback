package lang

import (
	"fmt"
	"io"
	"os"
	"strings"

	"go.starlark.net/starlark"
	"go.starlark.net/starlarkstruct"

	"github.com/dihedron/quarterback/internal/inventory"
)

// LoadInventory builds the inventory from inventory.star files, merged in
// order (spec §5). An inventory file sees only host(), group(), secret() and
// struct(); it cannot load modules or run operations.
func LoadInventory(files []string, maxSteps uint64) (*inventory.Inventory, error) {
	return LoadInventorySources(files, maxSteps, nil)
}

// PluginSource is the prefix of an inventory source that a plugin lists.
const PluginSource = "plugin:"

// LoadInventorySources is LoadInventory for sources that are files or
// "plugin:NAME"; list adds the hosts of plugin NAME.
func LoadInventorySources(sources []string, maxSteps uint64, list func(b *inventory.Builder, plugin string) error) (*inventory.Inventory, error) {
	if maxSteps == 0 {
		maxSteps = DefaultMaxSteps
	}
	b := inventory.NewBuilder()
	for _, file := range sources {
		if name, ok := strings.CutPrefix(file, PluginSource); ok {
			if list == nil {
				return nil, fmt.Errorf("inventory %s: no plugins here", file)
			}
			if err := list(b, name); err != nil {
				return nil, fmt.Errorf("inventory %s: %w", file, err)
			}
			continue
		}
		if err := addInventory(b, file, maxSteps); err != nil {
			return nil, err
		}
	}
	return b.Build()
}

func addInventory(b *inventory.Builder, file string, maxSteps uint64) error {
	f, err := os.Open(file) //nolint:gosec // the operator names the inventory
	if err != nil {
		return fmt.Errorf("inventory: %w", err)
	}
	defer func() { _ = f.Close() }()
	src, err := io.ReadAll(io.LimitReader(f, MaxModuleSize+1))
	if err != nil {
		return fmt.Errorf("inventory %s: %w", file, err)
	}
	if len(src) > MaxModuleSize {
		return fmt.Errorf("inventory %s: larger than %d bytes", file, MaxModuleSize)
	}
	predeclared := starlark.StringDict{
		"struct": starlark.NewBuiltin("struct", starlarkstruct.Make),
		"secret": starlark.NewBuiltin("secret", builtinSecret),
		"host": starlark.NewBuiltin("host", func(_ *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
			spec, err := hostSpec(fn.Name(), args, kwargs)
			if err != nil {
				return nil, err
			}
			if err := b.AddHost(spec); err != nil {
				return nil, err
			}
			return starlark.None, nil
		}),
		"group": starlark.NewBuiltin("group", func(_ *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
			var (
				name   string
				vars   *starlark.Dict
				access access
			)
			if err := starlark.UnpackArgs(fn.Name(), args, kwargs, append([]any{"name", &name, "vars?", &vars}, access.args()...)...); err != nil {
				return nil, err
			}
			var m map[string]any
			if vars != nil {
				v, err := FromStarlark(vars, KeepSecrets)
				if err != nil {
					return nil, fmt.Errorf("%s: vars%w", fn.Name(), prefixed(err))
				}
				m = v.(map[string]any)
			}
			a, err := access.Access()
			if err != nil {
				return nil, fmt.Errorf("%s: %w", fn.Name(), err)
			}
			if err := b.AddGroup(name, m, a); err != nil {
				return nil, err
			}
			return starlark.None, nil
		}),
	}
	thr := &starlark.Thread{
		Name: "inventory " + file,
		Load: func(*starlark.Thread, string) (starlark.StringDict, error) {
			return nil, fmt.Errorf("an inventory file cannot load modules")
		},
		Print: func(*starlark.Thread, string) {},
	}
	thr.SetMaxExecutionSteps(maxSteps)
	if _, err := starlark.ExecFileOptions(fileOptions, thr, file, src, predeclared); err != nil {
		return fmt.Errorf("inventory: %w", located(err))
	}
	return nil
}
