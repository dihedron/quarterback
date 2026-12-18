// Package command is tachyon's command line: tachyon <object> <verb>, parsed
// with go-flags. Only the version command exists so far; the commands of
// the engine (run, check, lint, inventory, plugin, ...) come with the specs
// in .specs/.
package command

import "github.com/dihedron/tachyon/internal/command/version"

// Commands is the set of top-level commands.
type Commands struct {
	Version version.Version `command:"version" description:"Show the version and exit"`
}
