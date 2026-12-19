// Package std is the plugin embedded in the binary (spec §6): it speaks the
// same protocol as the others, over memory. For now it holds cmd.run; the
// other namespaces come with the core operations (plan M8).
package std

import (
	_ "embed"
	"strings"
	"unicode/utf8"

	"github.com/dihedron/quarterback/pkg/sdk"
)

// Name is the name of the embedded plugin.
const Name = "std"

//go:embed cmd_run.sh
var cmdRun string

type runIn struct {
	Argv  []string `quarterback:"argv,required" doc:"the command and its arguments, run without a shell"`
	Dir   sdk.Path `quarterback:"dir" doc:"directory to run it in"`
	Stdin []byte   `quarterback:"stdin" doc:"what the command reads on its standard input"`
	OK    []int    `quarterback:"ok_codes" doc:"exit codes that are a success (default: 0)"`
}

type runOut struct {
	ExitCode int    `quarterback:"exit_code"`
	Stdout   string `quarterback:"stdout"`
	Stderr   string `quarterback:"stderr"`
}

// Plugin returns the std plugin; version is the engine's.
func Plugin(version string) *sdk.Plugin {
	return &sdk.Plugin{
		Name: Name, Version: version, Doc: "The operations built into quarterback",
		Namespaces: []sdk.Namespace{{
			Name: "cmd",
			Operations: []sdk.Operation{sdk.TargetOp[runIn, runOut]{
				Name: "run", Doc: "Run a command; it always counts as a change",
				Apply: run,
			}},
		}},
	}
}

func run(ctx sdk.Ctx, h sdk.Host, in runIn, _ sdk.Plan[runOut]) (runOut, error) {
	if len(in.Argv) == 0 || in.Argv[0] == "" {
		return runOut{}, sdk.Errorf("invalid_argument", "argv: no command")
	}
	r, err := h.Exec(ctx, sdk.Script{Name: "cmd_run", Text: cmdRun, Args: append([]string{string(in.Dir)}, in.Argv...), Stdin: in.Stdin})
	if err != nil {
		return runOut{}, err
	}
	if len(in.OK) == 0 {
		in.OK = []int{0}
	}
	for _, c := range in.OK {
		if r.ExitCode == c {
			return runOut{ExitCode: c, Stdout: string(r.Stdout), Stderr: string(r.Stderr)}, nil
		}
	}
	msg := tail(strings.TrimSpace(string(r.Stderr)), 500)
	if msg != "" {
		msg = ": " + msg
	}
	return runOut{}, sdk.Errorf("exit_code", "%s: exit code %d%s", in.Argv[0], r.ExitCode, msg)
}

// tail keeps the end of s, where a command says why it failed.
func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[len(s)-n:]
	for !utf8.RuneStart(s[0]) {
		s = s[1:]
	}
	return "..." + s
}
