package lang

import (
	"strings"
	"testing"
)

func TestShellCommands(t *testing.T) {
	tests := []struct {
		name  string
		bash  bool
		text  string
		uses  string // name@line, space-separated
		finds string // a substring of each finding, | separated
	}{
		{name: "base and builtins", text: "set -eu\nprintf '%s\\n' x | sed s/x/y/ | awk '{print}'\n[ -f /x ] && cat /x\n", uses: "set@1 printf@2 sed@2 awk@2 [@3 cat@3"},
		{name: "a tool", text: "curl -fsS https://example.org\n", uses: "curl@1"},
		{name: "a path is its base name", text: "/usr/bin/curl -V\n", uses: "curl@1"},
		{name: "quoted name", text: "'curl' -V\n", uses: "curl@1"},
		{name: "subshells and substitutions", text: "x=$(jq .a f)\n( grep a b )\ny=`head -1 f`\n", uses: "jq@1 grep@2 head@3"},
		{name: "control flow", text: "if test -n \"$a\"; then sort f; fi\nfor i in 1 2; do wc -l f; done\ncase $a in x) tr a b;; esac\n", uses: "test@1 sort@1 wc@2 tr@3"},
		{name: "own functions", text: "check() { psql -c 1; }\napply() { check; }\ncheck\n", uses: "psql@1"},
		{name: "srlib", text: "sr_emit out a b\nsr_fail x y\n", uses: "sr_emit@1 sr_fail@2"},
		{name: "assignment only", text: "a=1\nexport b=2\n", uses: "export@2"},
		{name: "command -v is a lookup", text: "command -v curl >/dev/null\n", uses: ""},
		{name: "command runs", text: "command curl -V\n", uses: "curl@1"},
		{name: "exec runs", text: "exec curl -V\n", uses: "curl@1"},
		{name: "exec redirects", text: "exec >/dev/null 2>&1\n", uses: ""},
		{name: "trap is parsed", text: "trap 'rm -f /tmp/x; jq . f' EXIT\ntrap - EXIT\ntrap '' INT\n", uses: "trap@1 rm@1 jq@1 trap@2 trap@3"},
		{name: "env without a command", text: "env\n", uses: "env@1"},
		{name: "find without exec", text: "find / -name x\n", uses: "find@1"},
		{name: "bash dialect", bash: true, text: "declare -a a\n[[ -n $x ]] && mapfile -t l < f\n", uses: "mapfile@2"},

		{name: "a shell fed a quoted here-document", text: "x=1\nbash -s <<'EOF'\nshopt -s nullglob\njq . f\nEOF\nsh -s a b <<\"END\"\ngrep x y\nEND\n", uses: "bash@2 shopt@3 jq@4 sh@6 grep@7"},
		{name: "a here-document is read in its shell's dialect", text: "sh -s <<'EOF'\n[[ -n x ]]\nEOF\n", uses: "sh@1", finds: "line 2:"},
		{name: "a wrapper feeds a shell", text: "unshare -m sh -s a <<'EOF' | tr -d x\nexec oscap x\nEOF\n", uses: "unshare@1 sh@1 oscap@2 tr@1"},
		{name: "a wrapper runs a command", text: "unshare -m oscap x\n", finds: "line 1: unshare runs other commands"},
		{name: "code in a here-document", text: "bash -s <<'EOF'\neval x\nEOF\n", uses: "bash@1", finds: "line 2: eval runs code"},
		{name: "an unquoted here-document expands", text: "bash -s <<EOF\n$x\nEOF\n", finds: "line 1: bash runs code"},
		{name: "variable as command", text: "\"$tool\" -x\n", finds: "line 1: command name is not a literal"},
		{name: "substitution as command", text: "$(which curl) -V\n", uses: "which@1", finds: "line 1: command name is not a literal"},
		{name: "eval", text: "eval \"$x\"\n", finds: "line 1: eval runs code"},
		{name: "dot", text: ". /etc/profile\n", finds: "line 1: . runs code"},
		{name: "source", bash: true, text: "source /etc/profile\n", finds: "line 1: source runs code"},
		{name: "a shell", text: "sh -c 'curl x'\n", finds: "line 1: sh runs code"},
		{name: "bash", text: "bash script.sh\n", finds: "line 1: bash runs code"},
		{name: "xargs", text: "ls | xargs rm\n", uses: "ls@1", finds: "line 1: xargs runs other commands"},
		{name: "nohup", text: "nohup curl x &\n", finds: "line 1: nohup runs other commands"},
		{name: "timeout", text: "timeout 5 curl x\n", finds: "line 1: timeout runs other commands"},
		{name: "env with a command", text: "env A=1 curl x\n", finds: "line 1: env runs other commands"},
		{name: "find exec", text: "find / -exec rm {} +\n", finds: "line 1: find -exec runs other commands"},
		{name: "sudo", text: "sudo id\n", finds: "line 1: sudo is the engine's: use _become"},
		{name: "doas", text: "doas id\n", finds: "line 1: doas is the engine's: use _become"},
		{name: "command with a variable", text: "command \"$x\"\n", finds: "line 1: command name is not a literal"},
		{name: "trap with a variable", text: "trap \"$x\" EXIT\n", uses: "trap@1", finds: "line 1: trap runs code that is not a literal"},
		{name: "bashism in sh", text: "[[ -n x ]]\n", finds: "not POSIX sh|1:"},
		{name: "syntax error", text: "if then\n", finds: "1:"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			uses, finds := shellCommands(tc.text, tc.bash)
			var got []string
			for _, u := range uses {
				got = append(got, u.String())
			}
			if g := strings.Join(got, " "); g != tc.uses {
				t.Errorf("uses = %q, want %q", g, tc.uses)
			}
			if tc.finds == "" {
				if len(finds) > 0 {
					t.Errorf("findings = %v, want none", finds)
				}
				return
			}
			if len(finds) == 0 {
				t.Fatalf("no finding, want %q", tc.finds)
			}
			all := ""
			for _, f := range finds {
				all += f.String() + "\n"
			}
			ok := false
			for _, want := range strings.Split(tc.finds, "|") {
				if strings.Contains(all, want) {
					ok = true
				}
			}
			if !ok {
				t.Errorf("findings = %q, want %q", all, tc.finds)
			}
		})
	}
}

func TestShellBase(t *testing.T) {
	for _, n := range []string{"cat", "printf", "mkdir", "rmdir", "mv", "rm", "chmod", "chown", "ls", "sed", "awk", "od", "dd", "cut", "id", "date", "cd", "read", "test", "[", "echo", "command", "sr_emit"} {
		if !shellBase(n, false) {
			t.Errorf("%s is not in the base set", n)
		}
	}
	for _, n := range []string{"curl", "grep", "sudo", "declare", "psql"} {
		if shellBase(n, false) {
			t.Errorf("%s is in the base set of sh", n)
		}
	}
	if !shellBase("declare", true) {
		t.Error("declare is not a bash builtin")
	}
}

func FuzzShellCommands(f *testing.F) {
	for _, s := range []string{"curl x | jq .", "trap 'eval x' EXIT", "f() { g; }; f", "$(a) b", "find / -exec x {} \\;", "case x in y) z;; esac", "a=$(b <<EOF\nc\nEOF\n)"} {
		f.Add(s, false)
		f.Add(s, true)
	}
	f.Fuzz(func(t *testing.T, text string, bash bool) {
		if len(text) > 1<<16 {
			return
		}
		uses, _ := shellCommands(text, bash)
		for _, u := range uses {
			if u.name == "" {
				t.Fatalf("empty command name from %q", text)
			}
		}
	})
}
