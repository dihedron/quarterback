// Package command is quarterback's command line: quarterback <object> <verb>,
// parsed with go-flags. The process commands (version, completion) live here;
// each object (play, inventory, record, ...) gets its package under
// internal/command as its milestone lands (.specs/quarterback-plan.md).
package command

import (
	"github.com/dihedron/quarterback/internal/command/inventory"
	"github.com/dihedron/quarterback/internal/command/play"
	"github.com/dihedron/quarterback/internal/command/record"
	"github.com/dihedron/quarterback/internal/command/version"
)

// Commands is the set of top-level commands.
type Commands struct {
	Completion Completion          `command:"completion" description:"Print the completion script of a shell: bash, fish, powershell or zsh"`
	Inventory  inventory.Inventory `command:"inventory" description:"Inspect the inventory"`
	Play       play.Play           `command:"play" description:"Run and check plays"`
	Record     record.Record       `command:"record" description:"Inspect run records"`
	Version    version.Version     `command:"version" description:"Show the version and exit"`
}
