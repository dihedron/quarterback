// Package command is sidereal's command line: sidereal <object> <verb>,
// parsed with go-flags. The process commands (version, completion) live here;
// each object (play, inventory, record, ...) gets its package under
// internal/command as its milestone lands (.specs/sidereal-plan.md).
package command

import (
	"github.com/dihedron/sidereal/internal/command/config"
	"github.com/dihedron/sidereal/internal/command/inventory"
	"github.com/dihedron/sidereal/internal/command/operation"
	"github.com/dihedron/sidereal/internal/command/play"
	"github.com/dihedron/sidereal/internal/command/plugin"
	"github.com/dihedron/sidereal/internal/command/record"
	"github.com/dihedron/sidereal/internal/command/version"
)

// Commands is the set of top-level commands.
type Commands struct {
	Completion Completion          `command:"completion" description:"Print the completion script of a shell: bash, fish, powershell or zsh"`
	Config     config.Config       `command:"config" description:"Inspect the configuration of the project"`
	Inventory  inventory.Inventory `command:"inventory" description:"Inspect the inventory"`
	Operation  operation.Operation `command:"operation" description:"Describe the operations plugins provide"`
	Play       play.Play           `command:"play" description:"Run and check plays"`
	Plugin     plugin.Plugin       `command:"plugin" description:"Install, pin and list plugins"`
	Record     record.Record       `command:"record" description:"Inspect run records"`
	Version    version.Version     `command:"version" description:"Show the version and exit"`
}
