package command

import (
	"testing"

	"github.com/jessevdk/go-flags"
)

// the root parses its one command and refuses anything else
func TestCommands(t *testing.T) {
	for _, c := range []struct {
		args []string
		ok   bool
	}{
		{[]string{"version"}, true},
		{[]string{"version", "-v"}, true},
		{[]string{"version", "--verbose"}, true},
		{[]string{"nosuch"}, false},
		{[]string{"version", "--nosuch"}, false},
	} {
		var cmds Commands
		p := flags.NewParser(&cmds, flags.HelpFlag|flags.PassDoubleDash)
		p.CommandHandler = func(flags.Commander, []string) error { return nil } // parse only
		if _, err := p.ParseArgs(c.args); (err == nil) != c.ok {
			t.Errorf("%v: got %v, want ok=%v", c.args, err, c.ok)
		}
	}
}
