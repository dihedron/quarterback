package command

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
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
		for _, w := range []string{"version", "completion", "record list", "record diff", "play run", "play lint", "inventory show", "--param", "--limit", "--verbose", "--check-for-updates", "--exit-code"} {
			if sh == "fish" {
				w = strings.Replace(w, "--", "-l ", 1)
			}
			if !strings.Contains(out, w) {
				t.Errorf("%s: no %q", sh, w)
			}
		}
		if !strings.Contains(out, "quarterback") {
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
	f := filepath.Join(t.TempDir(), "quarterback.bash")
	if err := os.WriteFile(f, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	for line, want := range map[string]string{
		"quarterback ver":                "version",
		"quarterback comp":               "completion",
		"quarterback version --ver":      "--verbose",
		"quarterback version --chec":     "--check-for-updates",
		"quarterback rec":                "record",
		"quarterback record sh":          "show",
		"quarterback record diff --exit": "--exit-code",
	} {
		words := strings.Fields(line)
		cmd := `source "$1"; COMP_WORDS=(` + strings.Join(words, " ") + `); COMP_CWORD=$((${#COMP_WORDS[@]}-1)); _quarterback; printf '%s\n' "${COMPREPLY[@]}"`
		out, err := exec.Command(bash, "-c", cmd, "x", f).CombinedOutput() //nolint:gosec // a test running its own script
		if err != nil || !strings.Contains("\n"+string(out), "\n"+want+"\n") {
			t.Errorf("%q: %v\n%s", line, err, out)
		}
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
