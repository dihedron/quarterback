// Package command is sidereal's command line: sidereal <object> <verb>,
// parsed with go-flags. The process commands (version, completion) live here;
// each object (course, fleet, logbook, ...) gets its package under
// internal/command as its milestone lands (.specs/sidereal-plan.md).
package command

import (
	"github.com/dihedron/sidereal/internal/command/config"
	"github.com/dihedron/sidereal/internal/command/course"
	"github.com/dihedron/sidereal/internal/command/fleet"
	"github.com/dihedron/sidereal/internal/command/logbook"
	"github.com/dihedron/sidereal/internal/command/operation"
	"github.com/dihedron/sidereal/internal/command/plugin"
	"github.com/dihedron/sidereal/internal/command/version"
)

// Commands is the set of top-level commands.
type Commands struct {
	Completion Completion          `command:"completion" description:"Print the completion script of a shell: bash, fish, powershell or zsh"`
	Config     config.Config       `command:"config" description:"Inspect the configuration of the project"`
	Fleet      fleet.Fleet         `command:"fleet" description:"Inspect the fleet"`
	Operation  operation.Operation `command:"operation" description:"Describe the operations plugins provide"`
	Course     course.Course       `command:"course" description:"Apply and preflight courses"`
	Plugin     plugin.Plugin       `command:"plugin" description:"Install, pin and list plugins"`
	Logbook    logbook.Logbook     `command:"logbook" description:"Inspect the logbook of past runs"`
	Version    version.Version     `command:"version" description:"Show the version and exit"`
}
