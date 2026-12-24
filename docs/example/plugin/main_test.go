package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/dihedron/sidera/pkg/sdk/sdktest"
)

// tag::test[]
// The operation keeps the contract of an idempotent one, on this machine.
func TestLine(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil || os.Getuid() < 0 {
		t.Skip("no POSIX sh here")
	}
	file := filepath.Join(t.TempDir(), "motd")
	sdktest.Idempotent(t, plugin(), sdktest.Shell{},
		`example.line(h, path = "`+file+`", line = "hello")`)
}

// end::test[]
