package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/dihedron/sidereal/internal/command"
	"github.com/dihedron/sidereal/internal/exitcode"
	"github.com/jessevdk/go-flags"
)

func main() {
	os.Exit(run())
}

// run parses the command line and runs the command; it returns the exit
// status of spec §11, so that cleanup runs before the process exits.
func run() int {
	defer cleanup()

	options := command.Commands{}
	_, err := flags.NewParser(&options, flags.HelpFlag|flags.PassDoubleDash).Parse()
	if err == nil {
		return exitcode.OK
	}
	var flagsErr *flags.Error
	if errors.As(err, &flagsErr) {
		if flagsErr.Type == flags.ErrHelp {
			_, _ = fmt.Fprintln(os.Stdout, flagsErr.Message)
			return exitcode.OK
		}
		_, _ = fmt.Fprintln(os.Stderr, err)
		return exitcode.Usage
	}
	if msg := exitcode.Message(err); msg != "" {
		_, _ = fmt.Fprintln(os.Stderr, "sidereal:", msg)
	}
	return exitcode.Of(err)
}
