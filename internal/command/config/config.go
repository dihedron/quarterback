// Package config is the config object of the command line (spec §13):
// quarterback config show, the settings in force and where each comes from.
package config

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"github.com/dihedron/quarterback/internal/config"
	"github.com/dihedron/quarterback/internal/exitcode"
	"github.com/dihedron/quarterback/internal/plugin"
)

// Stdout is where the commands print; tests replace it.
var Stdout io.Writer = os.Stdout

// Config groups the verbs on the configuration.
type Config struct {
	Show Show `command:"show" description:"Print the settings in force, with the file and line of each; secrets as references"`
}

// Show prints the configuration of the project of the current directory.
type Show struct {
	Output string `long:"output" short:"o" description:"Rendering: plain or json" default:"plain" choice:"plain" choice:"json"`
}

// Execute prints one setting per line. It asks the plugins for the settings
// they know, but does not configure them: no secret is read.
func (c *Show) Execute([]string) error {
	root, err := plugin.Root(".")
	if err != nil {
		return err
	}
	cfg, err := config.Load(root)
	if err != nil {
		return exitcode.With(exitcode.Usage, err)
	}
	plugins, err := plugin.Open(context.Background(), plugin.Options{Root: root, Config: cfg, Manifests: true})
	if err != nil {
		return exitcode.With(exitcode.Usage, err)
	}
	defer plugins.Close()
	theirs, err := plugins.Describe()
	if err != nil {
		return exitcode.With(exitcode.Usage, err)
	}
	all := append(cfg.Settings(), theirs...)
	if c.Output == "json" {
		enc := json.NewEncoder(Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(all)
	}
	w := tabwriter.NewWriter(Stdout, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "SETTING\tVALUE\tORIGIN") // Flush reports errors
	for _, s := range all {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\n", s.Name, s.Value, s.Origin)
	}
	return w.Flush()
}
