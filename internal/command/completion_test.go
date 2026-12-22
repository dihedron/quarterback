package command

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jessevdk/go-flags"
)

// run parses args as the program does and gives what the command printed.
func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	was := stdout
	stdout = &out
	t.Cleanup(func() { stdout = was })
	var cmds Commands
	_, err := flags.NewParser(&cmds, flags.HelpFlag|flags.PassDoubleDash).ParseArgs(args)
	return out.String(), err
}

// each shell gets a script with every command and its options
func TestCompletion(t *testing.T) {
	for _, sh := range shells {
		out, err := run(t, "completion", sh)
		if err != nil {
			t.Fatalf("%s: %v", sh, err)
		}
		for _, w := range []string{"version", "completion", "logbook list", "logbook diff", "course apply", "course preflight", "fleet show", "--param", "--limit", "--verbose", "--check-for-updates", "--exit-code"} {
			if sh == "fish" {
				w = strings.Replace(w, "--", "-l ", 1)
			}
			if !strings.Contains(out, w) {
				t.Errorf("%s: no %q", sh, w)
			}
		}
		if !strings.Contains(out, "sidereal") {
			t.Errorf("%s: the script does not name the program", sh)
		}
	}
}

func TestCompletionUnknownShell(t *testing.T) {
	if _, err := run(t, "completion", "tcsh"); err == nil || !strings.Contains(err.Error(), "bash, fish, powershell, zsh") {
		t.Errorf("tcsh: %v", err)
	}
	if _, err := run(t, "completion"); err == nil {
		t.Error("no shell: no error")
	}
}

// the bash script completes commands and the options of a command
func TestCompletionBash(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	script, err := run(t, "completion", "bash")
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(t.TempDir(), "sidereal.bash")
	if err := os.WriteFile(f, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	for line, want := range map[string]string{
		"sidereal ver":                 "version",
		"sidereal comp":                "completion",
		"sidereal version --ver":       "--verbose",
		"sidereal version --chec":      "--check-for-updates",
		"sidereal log":                 "logbook",
		"sidereal logbook sh":          "show",
		"sidereal logbook diff --exit": "--exit-code",
	} {
		words := strings.Fields(line)
		cmd := `source "$1"; COMP_WORDS=(` + strings.Join(words, " ") + `); COMP_CWORD=$((${#COMP_WORDS[@]}-1)); _sidereal; printf '%s\n' "${COMPREPLY[@]}"`
		out, err := exec.Command(bash, "-c", cmd, "x", f).CombinedOutput() //nolint:gosec // a test running its own script
		if err != nil || !strings.Contains("\n"+string(out), "\n"+want+"\n") {
			t.Errorf("%q: %v\n%s", line, err, out)
		}
	}
	// filenames with spaces or glob characters must not split or expand
	work := t.TempDir()
	for _, name := range []string{"my course.star", "a1b.star"} {
		if err := os.WriteFile(filepath.Join(work, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := `cd "$2" && source "$1"; COMP_WORDS=(sidereal course apply my); COMP_CWORD=3; _sidereal; printf '<%s>\n' "${COMPREPLY[@]}"`
	out, err := exec.Command(bash, "-c", cmd, "x", f, work).CombinedOutput() //nolint:gosec // a test running its own script
	if err != nil || !strings.Contains(string(out), "<my course.star>\n") {
		t.Errorf("filename with space: %v\n%s", err, out)
	}
	if runtime.GOOS == "windows" { // it has no names with a glob character
		return
	}
	if err := os.WriteFile(filepath.Join(work, "a*b.star"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd = `cd "$2" && source "$1"; COMP_WORDS=(sidereal course apply 'a*'); COMP_CWORD=3; _sidereal; printf '<%s>\n' "${COMPREPLY[@]}"`
	out, err = exec.Command(bash, "-c", cmd, "x", f, work).CombinedOutput() //nolint:gosec // a test running its own script
	if err != nil || strings.Contains(string(out), "<a1b.star>") || !strings.Contains(string(out), "<a*b.star>\n") {
		t.Errorf("filename with glob: %v\n%s", err, out)
	}
}

// the quoting helpers keep every shell's special characters inert
func TestQuote(t *testing.T) {
	for in, want := range map[string]string{
		"it's":   `'it'\''s'`,
		"a\n  b": `'a b'`,
	} {
		if got := quoteSh(in); got != want {
			t.Errorf("quoteSh(%q) = %s, want %s", in, got, want)
		}
	}
	if got := quoteFish(`a\b'c`); got != `'a\\b\'c'` {
		t.Errorf("quoteFish: %s", got)
	}
	if got := quotePS("it's"); got != `'it''s'` {
		t.Errorf("quotePS: %s", got)
	}
}
